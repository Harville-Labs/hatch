# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after mcp.sh. Proves a User's environment Secret, hatch-env-<user>, reaches that User's SSH
# sessions and no one else's, never shows in tool output, the Sandbox or the logs, and that admission refuses a
# pod or a warm pool template that mounts another User's Secret.

env_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: env-probe, labels: {hatch.harville.dev/owner: $1}}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, seccompProfile: {type: RuntimeDefault}}
  containers: [{name: c, image: $workspace_image, securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}}]
  volumes: [{name: env, secret: {secretName: hatch-env-ada}}]
POD
}

prove_env() {
  step "prove a User's environment Secret reaches only their sessions"
  got=$(client "$work/client" 'printenv E2E_PROVIDER_KEY' 2>&1 || true)
  [ "$got" = "$env_value" ] && pass "a non-interactive ssh command gets the owner's variable" ||
    fail "a non-interactive ssh command gets the owner's variable: got '$got'"
  got=$(client "$work/client" "bash -lc 'printenv E2E_PROVIDER_KEY'" 2>&1 || true)
  [ "$got" = "$env_value" ] && pass "a login shell gets the owner's variable" ||
    fail "a login shell gets the owner's variable: got '$got'"

  expect_mcp "another user creates a workspace" '"name":"theirs-env"' "$work/other" create_workspace \
    "{\"name\":\"theirs-env\",\"image\":\"$workspace_image\",\"size\":\"small\"}"
  kubectl -n "$namespace" wait --for=condition=Ready sandbox/theirs-env --timeout=180s >/dev/null
  got=$(ssh_as "$work/other" theirs-env 'printenv E2E_PROVIDER_KEY; ls /etc/hatch/env' 2>&1 || true)
  [ -z "$got" ] && pass "another user's workspace doesn't get the variable" ||
    fail "another user's workspace doesn't get the variable: got '$got'"
  mcp "$work/other" delete_workspace '{"name":"theirs-env","confirm":"theirs-env"}' >/dev/null

  for out in "$(mcp "$work/client" list_workspaces 2>&1)" "$(mcp "$work/client" get_workspace "{\"name\":\"$workspace\"}" 2>&1)" \
    "$(kubectl -n "$namespace" get sandbox "$workspace" -o yaml)" "$(kubectl -n "$namespace" logs deploy/hatch-gateway)" \
    "$(kubectl -n "$namespace" logs deploy/hatch-api)"; do
    if echo "$out" | grep -qF "$env_value"; then leaked=1; fi
  done
  [ -z "${leaked:-}" ] && pass "the value is absent from tool output, the Sandbox and the gateway and API logs" ||
    fail "the value shows in tool output, the Sandbox or the logs"

  env_pod ada | kubectl -n "$namespace" create --dry-run=server -f - >/dev/null 2>&1 &&
    pass "admission admits a pod of ada's that mounts hatch-env-ada" || fail "admission refuses a pod of ada's that mounts hatch-env-ada"
  if out=$(env_pod other | kubectl -n "$namespace" create --dry-run=server -f - 2>&1); then
    fail "admission refuses another user's pod that mounts hatch-env-ada: it was admitted"
  elif echo "$out" | grep -q 'hatch-env-<user>'; then
    pass "admission refuses another user's pod that mounts hatch-env-ada"
  else
    fail "admission refuses another user's pod that mounts hatch-env-ada: $out"
  fi

  if out=$(kubectl -n "$namespace" label --overwrite --dry-run=server sandbox "$workspace" hatch.harville.dev/owner=other 2>&1); then
    fail "admission refuses moving a workspace to another owner while its pod keeps the old owner's Secret: it was admitted"
  elif echo "$out" | grep -q 'must match the one in spec.podTemplate.metadata.labels'; then
    pass "admission refuses moving a workspace to another owner while its pod keeps the old owner's Secret"
  else
    fail "admission refuses moving a workspace to another owner while its pod keeps the old owner's Secret: $out"
  fi

  template=$({
    echo 'apiVersion: extensions.agents.x-k8s.io/v1beta1'
    echo 'kind: SandboxTemplate'
    echo 'metadata: {name: leaky}'
    echo 'spec:'
    sed -e '1,/^spec:$/d' -e '/runtimeClassName: kata/d' -e '/hatch.harville.dev\/owner: ada/d' examples/workspace.yaml
  })
  if out=$(echo "$template" | kubectl -n "$namespace" create --dry-run=server -f - 2>&1); then
    fail "admission refuses a warm pool template that mounts a user's environment Secret: it was admitted"
  elif echo "$out" | grep -q 'must not use a hatch-env-<user> or hatch-mcp-<workspace> Secret'; then
    pass "admission refuses a warm pool template that mounts a user's environment Secret"
  else
    fail "admission refuses a warm pool template that mounts a user's environment Secret: $out"
  fi

  kubectl -n "$namespace" create secret generic hatch-env-ada --from-literal=E2E_PROVIDER_KEY=rotated \
    --dry-run=client -o yaml | kubectl -n "$namespace" apply -f - >/dev/null
  for _ in $(seq 60); do
    [ "$(client "$work/client" 'printenv E2E_PROVIDER_KEY' 2>/dev/null)" = rotated ] && break
    sleep 3
  done
  [ "$(client "$work/client" 'printenv E2E_PROVIDER_KEY' 2>&1)" = rotated ] &&
    pass "a changed Secret reaches new sessions without a restart" || fail "a changed Secret reaches new sessions without a restart"
}
