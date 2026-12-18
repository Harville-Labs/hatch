# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves update_workspace resizes a running workspace's pod in place for a bigger size, keeping the
# pod and its processes, and restarts it for less memory.

pod_field() {
  kubectl -n "$namespace" get pod "$1" -o jsonpath="$2"
}

prove_resize() {
  ws=$1
  step "prove update_workspace resizes a running workspace in place"
  uid=$(pod_field "$ws" '{.metadata.uid}')
  # shellcheck disable=SC2016 # the workspace's shell expands $!
  ssh_as "$work/client" "$ws" 'nohup sleep 3600 >/dev/null 2>&1 & echo $! >~/resize-sleeper'
  if ! out=$(mcp "$work/client" update_workspace "{\"name\":\"$ws\",\"size\":\"medium\"}" 2>&1); then
    fail "update_workspace grows the workspace: $out"
    return
  fi
  printf "%s\n" "$out" | jq -e '.change == "resized" and .size == "medium" and (has("restartReason") | not)' >/dev/null &&
    pass "update_workspace reports a bigger size as resized in place" || fail "update_workspace to medium: $out"
  [ "$(pod_field "$ws" '{.metadata.uid}')" = "$uid" ] && pass "the resized workspace keeps its pod" ||
    fail "the pod changed from $uid to $(pod_field "$ws" '{.metadata.uid}')"
  restarts=$(pod_field "$ws" '{.status.containerStatuses[?(@.name=="workspace")].restartCount}')
  [ "$restarts" = 0 ] && pass "the resized workspace container never restarted" || fail "the workspace container restarted $restarts times"
  actual=$(pod_field "$ws" '{.status.containerStatuses[?(@.name=="workspace")].resources}')
  printf "%s\n" "$actual" | jq -e '.limits.cpu == "2" and .limits.memory == "4Gi" and .requests.cpu == "1"' >/dev/null &&
    pass "the kubelet runs the container at the medium size" || fail "the container runs with $actual"
  # shellcheck disable=SC2016 # the workspace's shell expands $(cat ...)
  expect_ok "a process started before the resize still runs" ssh_as "$work/client" "$ws" 'kill -0 "$(cat ~/resize-sleeper)"'

  if ! out=$(mcp "$work/client" update_workspace "{\"name\":\"$ws\",\"size\":\"small\"}" 2>&1); then
    fail "update_workspace shrinks the workspace: $out"
    return
  fi
  printf "%s\n" "$out" | jq -e '.change == "restarted" and (.restartReason | test("memory"))' >/dev/null &&
    pass "update_workspace restarts the workspace for less memory and says why" || fail "update_workspace to small: $out"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  [ "$(pod_field "$ws" '{.metadata.uid}')" != "$uid" ] && pass "less memory runs in a new pod" || fail "the pod $uid was kept for less memory"
}
