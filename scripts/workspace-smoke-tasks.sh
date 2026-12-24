tasks_container=hatch-tasks-smoke-$$
tasks_port=${HATCH_SMOKE_TASKS_PORT:-8228}

tasks_api() {
  method=$1 path=$2
  shift 2
  curl -fsS -X "$method" -H 'Authorization: Bearer smoke-tasks' "http://127.0.0.1:$tasks_port$path" "$@"
}

await_task() {
  for _ in $(seq 30); do
    if tasks_api GET "/tasks/$1?wait=1" | jq -e "$2" >/dev/null 2>&1; then return; fi
  done
  tasks_api GET "/tasks/$1" >&2
  return 1
}

task_state() {
  docker exec "$tasks_container" cat "/home/hatch/.local/state/hatch/tasks/$1/state"
}

prove_tasks() {
  mkdir -p "$work/tasks/.local/bin"
  cp crew/test/bin/claude "$work/tasks/.local/bin/claude"
  docker run --rm -u 0 -v "$work:/w" --entrypoint chown "$image" -R 1000:1000 /w/tasks
  docker run -d --name "$tasks_container" -p "127.0.0.1:$tasks_port:8224" -v "$work/tasks:/home/hatch" \
    -v "$work/sshd:/etc/hatch/sshd:ro" -v "$work/upstream:/etc/hatch/upstream:ro" \
    -e HATCH_SIGNIN_TOKEN=smoke-tasks "$image" >/dev/null
  for _ in $(seq 20); do
    if tasks_api GET /tasks >/dev/null 2>&1; then break; fi
    sleep 1
  done

  expect_ok "the task server refuses a caller without the sign-in token" sh -c \
    "test \"\$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:$tasks_port/tasks)\" = 401"
  id=$(tasks_api POST /tasks -d '{"harness":"claude","prompt":"sleep"}' | jq -r .id)
  for _ in $(seq 20); do
    if [ "$(task_state "$id" 2>/dev/null)" = running ]; then break; fi
    sleep 0.5
  done
  expect_ok "a running task writes the bare word running to its state file" sh -c \
    "test \"\$(docker exec $tasks_container cat /home/hatch/.local/state/hatch/tasks/$id/state)\" = running"
  expect_ok "crew runs claude headless with stream-json, as the workspace user" sh -c \
    "docker exec $tasks_container grep -qx 'claude -p --verbose --output-format stream-json --permission-mode bypassPermissions' /home/hatch/runs &&
     docker exec $tasks_container ps -eo user=,args= | grep -q '^hatch .*sleep 60'"
  expect_ok "cancel_task stops the agent" sh -c "tasks_api() { curl -fsS -X POST -H 'Authorization: Bearer smoke-tasks' \"http://127.0.0.1:$tasks_port\$1\"; }; tasks_api /tasks/$id/cancel | jq -e '.state == \"cancelled\"'"
  expect_ok "a cancelled task's state file says cancelled" sh -c "test \"\$(docker exec $tasks_container cat /home/hatch/.local/state/hatch/tasks/$id/state)\" = cancelled"

  id=$(tasks_api POST /tasks -d '{"harness":"claude","prompt":"fix the smoke bug"}' | jq -r .id)
  if await_task "$id" '.state == "succeeded" and (.answer | contains("fix the smoke bug")) and .pullRequests == ["https://github.com/o/r/pull/9"]'; then
    pass "a task succeeds with the agent's answer and pull request"
  else
    fail "a task succeeds with the agent's answer and pull request"
  fi
  tasks_api POST "/tasks/$id/messages" -d '{"prompt":"now add a test"}' >/dev/null
  if await_task "$id" '.state == "succeeded" and .turns == 2 and (.answer | contains("now add a test"))'; then
    pass "a follow-up runs a second turn"
  else
    fail "a follow-up runs a second turn"
  fi
  expect_ok "the follow-up resumes the agent's session" docker exec "$tasks_container" \
    grep -q -- '--resume 11111111-2222-3333-4444-555555555555' /home/hatch/runs
  expect_ok "the state file says succeeded" sh -c "test \"\$(docker exec $tasks_container cat /home/hatch/.local/state/hatch/tasks/$id/state)\" = succeeded"
  expect_ok "no prompt or answer reaches the container's log" sh -c \
    "! docker logs $tasks_container 2>&1 | grep -q -e 'smoke bug' -e 'add a test' -e 'pull/9'"

  expect_ok "the command server refuses a caller without the sign-in token" sh -c \
    "test \"\$(curl -s -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:$tasks_port/commands)\" = 401"
  ran=$(tasks_api POST /commands -d '{"command":"whoami; echo $PATH; exit 3"}')
  if printf "%s\n" "$ran" | jq -e '.state == "exited" and .exitCode == 3 and (.output | startswith("hatch\n") and contains("/home/hatch/.local/bin"))' >/dev/null; then
    pass "a command runs as the workspace user with a login shell's PATH"
  else
    fail "a command runs as the workspace user with a login shell's PATH: $ran"
  fi
  tasks_api POST /files/write -d '{"path":"notes/a.txt","content":"kept"}' >/dev/null
  expect_ok "a written file belongs to the workspace user" sh -c \
    "test \"\$(docker exec $tasks_container stat -c '%U %s' /home/hatch/notes/a.txt)\" = 'hatch 4'"
  docker rm -f "$tasks_container" >/dev/null
}
