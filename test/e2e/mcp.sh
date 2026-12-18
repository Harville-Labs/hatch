# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Drives the hatch MCP server through the gateway with the Go SDK's MCP client over
# `ssh -T hatch@<gateway>`, the way an agent harness does, and checks what each tool did in the cluster.

mcp() {
  mcp_key=$1
  mcp_tool=$2
  mcp_args=${3:-'{}'}
  # shellcheck disable=SC2086 # $ssh_opts is a word list of ssh options
  "$work/mcp" "$mcp_tool" "$mcp_args" -- ssh $ssh_opts -T -p "$port" -i "$mcp_key" hatch@127.0.0.1
}

expect_mcp() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp "$@" 2>&1) && echo "$out" | grep -q "$pattern"; then pass "$name"; else fail "$name: $out"; fi
}

expect_mcp_refused() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp "$@" 2>&1); then
    fail "$name: the call succeeded: $out"
  elif echo "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

ssh_as() {
  ssh_as_key=$1
  ssh_as_user=$2
  shift 2
  # shellcheck disable=SC2086 # $ssh_opts is a word list of ssh options
  ssh $ssh_opts -p "$port" -i "$ssh_as_key" "$ssh_as_user@127.0.0.1" "$@"
}

sandbox_field() {
  kubectl -n "$namespace" get sandbox "$1" -o jsonpath="$2" 2>&1
}

# The spec of examples/workspace.yaml without its owner: the owner label and the owner's environment Secret.
pool_template() {
  sed -e '1,/^spec:$/d' -e '/runtimeClassName: kata/d' -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" \
    -e '/hatch.harville.dev\/owner: ada/d' -e "/The owner's environment/d" \
    -e '/^            - name: env$/,/readOnly: true/d' -e '/^        - name: env$/,/defaultMode: 0440/d' \
    examples/workspace.yaml
}

prove_mcp() {
  step "prove the MCP server through the gateway"
  ws=agent
  next_image=${workspace_image%:*}:$tag-next

  tools=$(mcp "$work/client" tools)
  printf "%s\n" "$tools" | jq -e '.delete_workspace.destructiveHint == true and .list_workspaces.readOnlyHint == true and
    .update_workspace.destructiveHint == true and .create_workspace.destructiveHint == false' >/dev/null &&
    pass "tools carry readOnlyHint and destructiveHint" || fail "tool annotations: $tools"
  expect_mcp "list_workspaces shows the caller's workspaces" '"name":"dev-2"' "$work/client" list_workspaces
  expect_mcp_refused "an unlisted key can't reach the MCP server" 'Permission denied\|connect' "$work/stranger" list_workspaces

  expect_mcp "create_workspace makes a workspace" '"name":"agent"' "$work/client" create_workspace \
    "{\"name\":\"$ws\",\"image\":\"$workspace_image\",\"size\":\"small\",\"ttl\":\"2h\"}"
  [ "$(sandbox_field $ws '{.metadata.labels.hatch\.harville\.dev/owner}')" = ada ] &&
    pass "the new workspace belongs to the caller" || fail "owner label: $(sandbox_field $ws '{.metadata.labels}')"
  expect_mcp "get_workspace gives an ssh config that offers one key" 'IdentitiesOnly yes' "$work/client" get_workspace "{\"name\":\"$ws\"}"
  expect_ok "ssh reaches the workspace the MCP server created" ssh_as "$work/client" "$ws" 'echo mcp >~/mcp-marker'
  pod_resources=$(kubectl -n "$namespace" get pod "$ws" -o jsonpath='{.spec.containers[?(@.name=="workspace")].resources}')
  printf "%s\n" "$pod_resources" | jq -e '.requests.cpu == "500m" and .requests.memory == "2Gi" and .limits.cpu == "1" and .limits.memory == "2Gi"' >/dev/null &&
    pass "the small workspace's pod requests and is limited to the small size" || fail "pod resources: $pod_resources"

  quota=$(mcp "$work/client" get_quota 2>&1)
  printf "%s\n" "$quota" | jq -e '.quota.workspaces == 3 and .used.workspaces == 3 and .quota.cpu == "8"' >/dev/null &&
    pass "get_quota reports the quota and the three workspaces it counts" || fail "get_quota: $quota"
  expect_mcp_refused "create_workspace refuses a fourth workspace over the quota" 'over quota: 4 workspaces would exceed the quota of 3' \
    "$work/client" create_workspace "{\"name\":\"extra\",\"image\":\"$workspace_image\"}"
  expect_mcp_refused "create_workspace refuses an image outside the allowed list" 'images.allowed' \
    "$work/client" create_workspace '{"name":"evil","image":"docker.io/library/alpine:3"}'

  expect_mcp "sleep_workspace suspends it" '"state":"suspended"' "$work/client" sleep_workspace "{\"name\":\"$ws\"}"
  kubectl -n "$namespace" wait --for=delete "pod/$ws" --timeout=120s >/dev/null &&
    pass "the suspended workspace's pod is gone" || fail "the pod of $ws is still there"
  expect_mcp "wake_workspace resumes it" '"name":"agent"' "$work/client" wake_workspace "{\"name\":\"$ws\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  expect_ok "the woken workspace kept its home" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $ws@127.0.0.1 cat '~/mcp-marker' | grep -qx mcp"

  expect_mcp "update_workspace changes the image and restarts the pod" '"state"' "$work/client" update_workspace \
    "{\"name\":\"$ws\",\"image\":\"$next_image\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  pod_image=$(kubectl -n "$namespace" get pod "$ws" -o jsonpath='{.spec.containers[?(@.name=="workspace")].image}')
  [ "$pod_image" = "$next_image" ] && pass "the restarted pod runs the new image" || fail "the pod runs $pod_image"
  expect_ok "the updated workspace kept its home" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $ws@127.0.0.1 cat '~/mcp-marker' | grep -qx mcp"
  prove_resize "$ws"

  step "prove one user can't see or delete another's workspaces"
  expect_mcp "another user creates a workspace" '"name":"theirs"' "$work/other" create_workspace \
    "{\"name\":\"theirs\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\"}"
  if mcp "$work/client" list_workspaces | grep -q '"name":"theirs"'; then
    fail "the caller lists another user's workspace"
  else
    pass "list_workspaces hides another user's workspace"
  fi
  expect_mcp_refused "get_workspace can't see another user's workspace" 'no workspace with that name' \
    "$work/client" get_workspace '{"name":"theirs"}'
  expect_mcp_refused "delete_workspace can't delete another user's workspace" 'no workspace with that name' \
    "$work/client" delete_workspace '{"name":"theirs","confirm":"theirs"}'
  sandbox_field theirs '{.metadata.name}' | grep -qx theirs && pass "the other user's workspace still exists" ||
    fail "the other user's workspace is gone"
  expect_mcp "its owner deletes it" '"deleted":"theirs"' "$work/other" delete_workspace '{"name":"theirs","confirm":"theirs"}'

  step "prove delete needs confirmation"
  expect_mcp_refused "delete_workspace without confirm is refused" 'confirm must equal' \
    "$work/client" delete_workspace "{\"name\":\"$ws\"}"
  sandbox_field "$ws" '{.metadata.name}' | grep -qx "$ws" && pass "the unconfirmed delete left the workspace" ||
    fail "the workspace is gone after an unconfirmed delete"
  expect_mcp "delete_workspace with confirm deletes it" '"deleted":"agent"' "$work/client" delete_workspace \
    "{\"name\":\"$ws\",\"confirm\":\"$ws\"}"
  kubectl -n "$namespace" wait --for=delete "sandbox/$ws" --timeout=60s >/dev/null &&
    pass "the deleted workspace's Sandbox is gone" || fail "sandbox/$ws still exists"

  prove_request_workspace
}

prove_request_workspace() {
  step "prove request_workspace claims from a warm pool"
  {
    echo 'apiVersion: extensions.agents.x-k8s.io/v1beta1'
    echo 'kind: SandboxTemplate'
    echo 'metadata: {name: fast}'
    echo 'spec:'
    echo '  networkPolicyManagement: Unmanaged'
    pool_template
    echo '---'
    echo 'apiVersion: extensions.agents.x-k8s.io/v1beta1'
    echo 'kind: SandboxWarmPool'
    echo 'metadata: {name: fast}'
    echo 'spec: {replicas: 1, sandboxTemplateRef: {name: fast}}'
  } | kubectl -n "$namespace" apply -f - >/dev/null
  for _ in $(seq 90); do
    [ "$(kubectl -n "$namespace" get sandboxwarmpool fast -o jsonpath='{.status.readyReplicas}')" = 1 ] && break
    sleep 2
  done
  if ! out=$(mcp "$work/client" request_workspace '{"pool":"fast","ttl":"30m"}' 2>&1); then
    fail "request_workspace claims a ready workspace: $out"
    return
  fi
  claimed=$(printf "%s\n" "$out" | jq -r .name)
  printf "%s\n" "$out" | jq -e '.requested == true' >/dev/null && pass "request_workspace claims a ready workspace" ||
    fail "request_workspace: $out"
  expect_ok "ssh reaches the requested workspace" ssh_as "$work/client" "$claimed" true
  expect_mcp "delete_workspace deletes the requested workspace" "\"deleted\":\"$claimed\"" "$work/client" delete_workspace \
    "{\"name\":\"$claimed\",\"confirm\":\"$claimed\"}"
  kubectl -n "$namespace" wait --for=delete "sandbox/$claimed" --timeout=60s >/dev/null &&
    pass "deleting it removed the Sandbox" || fail "sandbox/$claimed still exists"
  [ -z "$(kubectl -n "$namespace" get sandboxclaim -l hatch.harville.dev/owner=ada -o name)" ] &&
    pass "deleting it removed the SandboxClaim" || fail "a SandboxClaim of ada is left"
}
