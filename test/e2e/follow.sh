# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves a workspace created without an image follows the default: after a new release the
# API saves the new image into it, its running pod stays while someone uses it, and the idler restarts it onto
# the new image, keeping its home, once nothing has used it for idler.updateAfter.

follow_field() {
  kubectl -n "$namespace" get "$1" follow -o jsonpath="$2"
}

prove_follow_default() {
  step "prove a workspace follows the default image to a new release"
  next_image=${workspace_image%:*}:$tag-next
  template_image ghcr.io/harville-labs/hatch/workspace:latest "$workspace_image"
  restart_api
  if ! out=$(mcp "$work/client" create_workspace '{"name":"follow","disk":"1Gi"}' 2>&1); then
    fail "create_workspace without an image: $out"
    return
  fi
  printf "%s\n" "$out" | jq -e --arg image "$workspace_image" '.followsDefault and .image == $image' >/dev/null &&
    pass "a workspace created without an image follows the default" || fail "create_workspace without an image: $out"
  kubectl -n "$namespace" wait --for=condition=Ready sandbox/follow --timeout=180s >/dev/null
  ssh_as "$work/client" follow 'echo kept >~/follow-marker; nohup sleep 3600 >/dev/null 2>&1 &'
  uid=$(follow_field pod '{.metadata.uid}')

  template_image "$workspace_image" "$next_image"
  restart_api
  for _ in $(seq 30); do
    [ "$(follow_field sandbox '{.spec.podTemplate.spec.containers[?(@.name=="workspace")].image}')" = "$next_image" ] && break
    sleep 1
  done
  [ "$(follow_field sandbox '{.spec.podTemplate.spec.containers[?(@.name=="workspace")].image}')" = "$next_image" ] &&
    pass "the API saves a new release's image into a following workspace" ||
    fail "the following workspace names $(follow_field sandbox '{.spec.podTemplate.spec.containers[?(@.name=="workspace")].image}')"
  sleep 40
  out=$(mcp "$work/client" get_workspace '{"name":"follow"}' 2>&1)
  [ "$(follow_field pod '{.metadata.uid}')" = "$uid" ] && printf "%s\n" "$out" | jq -e '.updatePending' >/dev/null &&
    pass "a workspace in use keeps its pod and reports the update pending" ||
    fail "the workspace in use: pod $(follow_field pod '{.metadata.uid}') (was $uid), get_workspace $out"

  ssh_as "$work/client" follow 'pkill -x sleep' || true
  for _ in $(seq 120); do
    running=$(follow_field pod '{.spec.containers[?(@.name=="workspace")].image}' 2>/dev/null || true)
    [ "$running" = "$next_image" ] && [ "$(follow_field sandbox '{.spec.operatingMode}')" = Running ] && break
    sleep 1
  done
  [ "$running" = "$next_image" ] && pass "the idler restarts the unused workspace onto the new image" ||
    fail "the unused workspace runs '$running', mode $(follow_field sandbox '{.spec.operatingMode}')"
  kubectl -n "$namespace" wait --for=condition=Ready sandbox/follow --timeout=180s >/dev/null
  expect_ok "the restarted workspace keeps its home" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client follow@127.0.0.1 cat '~/follow-marker' | grep -qx kept"
  [ -z "$(follow_field sandbox '{.metadata.annotations.hatch\.harville\.dev/restarting}')" ] &&
    pass "the idler clears its restart mark once the workspace runs" || fail "the restart mark is still set"

  mcp "$work/client" delete_workspace '{"name":"follow","confirm":"follow"}' >/dev/null
  kubectl -n "$namespace" wait --for=delete sandbox/follow --timeout=120s >/dev/null 2>&1 || true
  template_image "$next_image" ghcr.io/harville-labs/hatch/workspace:latest
  restart_api
}
