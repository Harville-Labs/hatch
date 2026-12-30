mcp() {
  mcp_key=$1
  mcp_tool=$2
  mcp_args=${3:-'{}'}
  "$work/mcp" "$mcp_tool" "$mcp_args" -- ssh -F "$ssh_config" -T -p "$port" -i "$mcp_key" hatch@127.0.0.1
}

expect_mcp() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp "$@" 2>&1) && printf "%s\n" "$out" | grep -q "$pattern"; then pass "$name"; else fail "$name: $out"; fi
}

expect_mcp_refused() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp "$@" 2>&1); then
    fail "$name: the call succeeded: $out"
  elif printf "%s\n" "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

ssh_as() {
  ssh_as_key=$1
  ssh_as_user=$2
  shift 2
  ssh -F "$ssh_config" -p "$port" -i "$ssh_as_key" "$ssh_as_user@127.0.0.1" "$@"
}

sandbox_field() {
  kubectl -n "$namespace" get sandbox "$1" -o jsonpath="$2" 2>&1
}

pool_template() {
  sed -e '1,/^spec:$/d' -e '/runtimeClassName: kata/d' -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" \
    -e '/hatch.harville.dev\/owner: ada/d' \
    -e '/^            - name: env$/,/readOnly: true/d' -e '/^        - name: env$/,/defaultMode: 0440/d' \
    examples/workspace.yaml
}

prove_commands() {
  mcp "$work/client" write_file "{\"workspace\":\"$ws\",\"path\":\"notes\",\"content\":\"one two\\n\"}" >/dev/null || fail "write_file"
  expect_mcp "edit_file changes part of a file" '"replacements":1' "$work/client" edit_file \
    "{\"workspace\":\"$ws\",\"path\":\"notes\",\"edits\":[{\"oldText\":\"two\",\"newText\":\"three\"}]}"
  expect_mcp "read_file reads the edited line" '"content":"one three' "$work/client" read_file \
    "{\"workspace\":\"$ws\",\"path\":\"notes\",\"line\":1}"

  out=$(mcp "$work/client" run_command "{\"workspace\":\"$ws\",\"command\":\"python3 -q\",\"terminal\":true,\"waitFor\":\">>> $\"}" 2>&1)
  if ! terminal=$(printf "%s\n" "$out" | jq -er 'select(.matched and .state == "running").id'); then
    fail "run_command starts a REPL on a terminal: $out"
    return
  fi
  pass "run_command starts a REPL on a terminal"
  expect_mcp "send_input types into it" '"matched":true.*n42' "$work/client" send_input \
    "{\"id\":\"$terminal\",\"input\":\"6 * 7\",\"enter\":true,\"waitFor\":\"^42\"}"
  expect_mcp "send_input presses ctrl-d" '"state":"exited"' "$work/client" send_input "{\"id\":\"$terminal\",\"key\":\"ctrl-d\"}"

  out=$(mcp "$work/client" run_command "{\"workspace\":\"$ws\",\"command\":\"echo kept; exit 5\"}" 2>&1)
  kept=$(printf "%s\n" "$out" | jq -r .id)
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

  expect_mcp "run_command runs a command in a workspace" '"exitCode":7' "$work/client" run_command \
    "{\"workspace\":\"$ws\",\"command\":\"exit 7\"}"
  prove_commands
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
    "$(command -v ssh) -F $ssh_config -p $port -i $work/client $ws@127.0.0.1 cat '~/mcp-marker' | grep -qx mcp"

  expect_mcp "a finished command is still readable after sleep and wake" '"exitCode":5.*"output":"kept"' "$work/client" get_command "{\"id\":\"$kept\"}"
  expect_mcp "list_commands shows it too" "\"id\":\"$kept\"" "$work/client" list_commands "{\"workspace\":\"$ws\"}"

  expect_mcp "update_workspace changes the image and restarts the pod" '"state"' "$work/client" update_workspace \
    "{\"name\":\"$ws\",\"image\":\"$next_image\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  pod_image=$(kubectl -n "$namespace" get pod "$ws" -o jsonpath='{.spec.containers[?(@.name=="workspace")].image}')
  [ "$pod_image" = "$next_image" ] && pass "the restarted pod runs the new image" || fail "the pod runs $pod_image"
  expect_ok "the updated workspace kept its home" sh -c \
    "$(command -v ssh) -F $ssh_config -p $port -i $work/client $ws@127.0.0.1 cat '~/mcp-marker' | grep -qx mcp"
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
