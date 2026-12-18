# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves the idler: only it reaches a workspace's activity report, a workspace
# with a process left running after its SSH session ends or a running agent task stays Running and
# says so on its Sandbox, an idle one is suspended, and ssh wakes it again.

workspace_mode() {
  kubectl -n "$namespace" get sandbox "$workspace" -o jsonpath='{.spec.operatingMode}'
}

workspace_in_use() {
  kubectl -n "$namespace" get sandbox "$workspace" -o jsonpath='{.metadata.annotations.hatch\.harville\.dev/in-use}'
}

prove_idle() {
  step "prove idle suspension"
  idle_ip=$(kubectl -n "$namespace" get pod "$workspace" -o jsonpath='{.status.podIP}')
  expect_unreachable control "a workspace's activity report" "$idle_ip" 8222
  expect_unreachable "$workspace-2" "another workspace's activity report" "$idle_ip" 8222

  expect_ok "a process started over SSH outlives the session" client "$work/client" 'nohup sleep 3600 >/dev/null 2>&1 &'
  sleep 25
  idle_seconds=$(in_pod "$workspace" 'curl -fsS localhost:8222/' | sed 's/.*"idleSeconds":\([0-9]*\).*/\1/')
  [ "${idle_seconds:-99}" -lt 15 ] && pass "the activity report counts the process as activity" ||
    fail "the activity report counts the process as activity: idle ${idle_seconds:-unknown}s"
  kubectl -n "$namespace" annotate --overwrite sandbox "$workspace" hatch.harville.dev/idle-timeout=20s >/dev/null
  sleep 45
  mode=$(workspace_mode)
  [ "$mode" = Running ] && pass "a workspace running a process after SSH ends stays Running" ||
    fail "a workspace running a process after SSH ends stays Running: it is $mode"
  in_use=$(workspace_in_use)
  [ "$in_use" = process ] && pass "the idler records that a process keeps the workspace in use" ||
    fail "the idler records that a process keeps the workspace in use: it recorded '$in_use'"

  expect_ok "the process stops and an agent task starts" client "$work/client" \
    'pkill -x sleep; mkdir -p ~/.local/state/hatch/tasks/e2e && echo running >~/.local/state/hatch/tasks/e2e/state'
  sleep 45
  mode=$(workspace_mode)
  in_use=$(workspace_in_use)
  [ "$mode" = Running ] && [ "$in_use" = task ] && pass "a workspace running an agent task stays Running and says so" ||
    fail "a workspace running an agent task stays Running and says so: it is $mode, in use by '$in_use'"
  expect_ok "the agent task ends" client "$work/client" 'echo succeeded >~/.local/state/hatch/tasks/e2e/state'
  for _ in $(seq 90); do
    [ "$(workspace_mode)" = Suspended ] && break
    sleep 1
  done
  mode=$(workspace_mode)
  [ "$mode" = Suspended ] && pass "the idler suspends a workspace idle past its timeout" ||
    fail "the idler suspends a workspace idle past its timeout: it is $mode"
  kubectl -n "$namespace" wait --for=delete "pod/$workspace" --timeout=120s >/dev/null
  kubectl -n "$namespace" annotate sandbox "$workspace" hatch.harville.dev/idle-timeout- >/dev/null
  expect_ok "ssh wakes a workspace the idler suspended and keeps its home" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $workspace@127.0.0.1 cat '~/e2e-marker' | grep -qx kept"
}
