# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after web.sh, whose signed-in cookie jars it reuses. ada makes an API token in the browser; a
# script uses it on /mcp to wake her workspace with a task server and run a task in it with a stand-in claude that prints claude's stream-json, read
# it, follow it up and list it; the token can't make tokens, stops working once revoked, and never reaches the log.

# task_call tool args calls a hatch MCP tool with the API token.
task_call() {
  mcp_http "$api_token" "$1" "$2"
}

# await_task id jq-filter polls get_task until its answer matches.
await_task() {
  for _ in $(seq 20); do
    task_call get_task "{\"id\":\"$1\",\"wait\":5}" 2>/dev/null | jq -e "$2" >/dev/null && return
  done
  task_call get_task "{\"id\":\"$1\"}"
  return 1
}

prove_web_tasks() {
  step "prove API tokens and agent tasks"
  out=$(web_call ada POST /api/tokens '{"name":"e2e-bot","expiresIn":"24h"}')
  api_token=$(printf "%s\n" "$out" | sed '$d' | jq -r .token)
  case $api_token in hatch_*) pass "ada makes an API token in the browser" ;; *) fail "POST /api/tokens: $out" ;; esac
  stored=$(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.apiTokens}')
  printf "%s\n" "$stored" | jq -e '.[0].name == "e2e-bot" and (.[0].hash | test("^[0-9a-f]{64}$"))' >/dev/null &&
    ! printf "%s\n" "$stored" | grep -q "$api_token" && pass "ada's User keeps the token's hash only" ||
    fail "ada's spec.apiTokens: $stored"
  out=$(curl -s -X POST -H "Authorization: Bearer $api_token" -H 'Content-Type: application/json' \
    --data '{"name":"successor"}' -w '\n%{http_code}' "$web_url/api/tokens")
  [ "$(printf "%s\n" "$out" | tail -1)" = 403 ] && pass "the token can't make a token" || fail "a token made a token: $out"

  client "$work/client" 'mkdir -p ~/.local/bin && cat >~/.local/bin/claude && chmod +x ~/.local/bin/claude' <crew/test/bin/claude
  out=$(task_call start_task "{\"workspace\":\"$workspace\",\"harness\":\"claude\",\"prompt\":\"x\"}" 2>&1 || true)
  printf "%s\n" "$out" | grep -q 'no task server' &&
    pass "start_task says a workspace applied without a sign-in token has no task server" || fail "start_task on $workspace: $out"
  expect_web "ada puts it to sleep, as that answer says" 200 '"state":"suspended"' ada POST "/api/workspaces/$workspace/sleep"
  kubectl -n "$namespace" wait --for=delete "pod/$workspace" --timeout=120s >/dev/null
  started=$(task_call start_task "{\"workspace\":\"$workspace\",\"harness\":\"claude\",\"prompt\":\"e2e secret prompt\"}" 2>&1 || true)
  id=$(printf "%s\n" "$started" | jq -r .id)
  case $id in "$workspace".t*) pass "start_task wakes it with a task server and runs a task with the token" ;; *) fail "start_task: $started" ;; esac
  await_task "$id" '.state == "succeeded" and (.answer | contains("e2e secret prompt")) and .pullRequests == ["https://github.com/o/r/pull/9"]' >/dev/null &&
    pass "get_task reports the agent's answer and pull request" || fail "get_task: $(task_call get_task "{\"id\":\"$id\"}")"
  [ "$(client "$work/client" "cat ~/.local/state/hatch/tasks/${id#*.}/state")" = succeeded ] &&
    pass "the task's state file is in ~/.local/state/hatch/tasks" || fail "no state file for $id"
  task_call send_task_message "{\"id\":\"$id\",\"prompt\":\"and a test\"}" >/dev/null || true
  await_task "$id" '.state == "succeeded" and .turns == 2' >/dev/null && pass "a follow-up runs a second turn" ||
    fail "send_task_message: $(task_call get_task "{\"id\":\"$id\"}")"
  client "$work/client" 'grep -q -- "--resume 11111111-2222-3333-4444-555555555555" ~/runs' &&
    pass "the follow-up resumes claude's session" || fail "claude's runs: $(client "$work/client" 'cat ~/runs')"
  expect_web "the workspace page lists the task" 200 "\"id\":\"$id\"" ada GET "/api/workspaces/$workspace/tasks"
  expect_web "other can't list ada's tasks" 404 'no workspace with that name' other GET "/api/workspaces/$workspace/tasks"

  install=$(curl -s -D - "$web_url/grok" | tr -d '\r')
  printf "%s\n" "$install" | head -1 | grep -q ' 200' && printf "%s\n" "$install" | grep -qi '^content-type: text/plain' &&
    printf "%s\n" "$install" | grep -q 'crew-checksums.txt' && pass "/grok serves crew's install script without sign-in" ||
    fail "GET /grok: $(printf "%s\n" "$install" | head -20)"

  expect_web "ada revokes the token" 200 '"tokens"' ada DELETE /api/tokens/e2e-bot
  if task_call list_tasks '{}' >/dev/null 2>&1; then fail "a revoked token still calls /mcp"; else pass "a revoked token is refused on /mcp"; fi
  logs=$(kubectl -n "$namespace" logs deploy/hatch-api)$(client "$work/client" 'cat ~/.local/state/hatch/*.log 2>/dev/null')
  if printf "%s\n" "$logs" | grep -q -e "$api_token" -e 'e2e secret prompt'; then fail "the token or a prompt reached a log"; else
    pass "neither the token nor the prompt reaches the API's or the workspace's logs"
  fi
}
