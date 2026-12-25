in_ws() {
  ssh_as "$work/client" "$ws_mcp" "$@"
}

ws_tool() {
  ws_tool_args=${2:-'{}'}
  in_ws "./mcp $1 '$ws_tool_args' -- ssh hatch-mcp"
}

expect_ws_tool() {
  name=$1
  pattern=$2
  shift 2
  if out=$(ws_tool "$@" 2>&1) && echo "$out" | grep -q "$pattern"; then pass "$name"; else fail "$name: $out"; fi
}

expect_ws_tool_refused() {
  name=$1
  pattern=$2
  shift 2
  if out=$(ws_tool "$@" 2>&1); then
    fail "$name: the call succeeded: $out"
  elif echo "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

mcp_key_of() {
  kubectl -n "$namespace" get secret "hatch-mcp-$1" -o jsonpath='{.data.id_ed25519}' | base64 -d >"$2"
  chmod 600 "$2"
}

spawned_state() {
  ws_tool get_task "{\"id\":\"$1\",\"wait\":5}" 2>/dev/null | jq -r .state
}

prove_spawn() {
  step "prove an agent spawns another on its own machine and collects its work"
  in_ws 'jq -e ".mcpServers.hatch.command == \"ssh\"" ~/.claude.json >/dev/null' &&
    pass "a workspace's Claude Code is connected to hatch" || fail "$(in_ws 'cat ~/.claude.json ~/.local/state/hatch/connect-mcp.log')"
  for _ in $(seq 30); do
    in_ws 'grep -q "^\[mcp_servers.hatch\]" ~/.codex/config.toml' 2>/dev/null && break
    sleep 2
  done
  in_ws 'grep -q "^\[mcp_servers.hatch\]" ~/.codex/config.toml' && pass "a workspace's Codex is connected to hatch" ||
    fail "$(in_ws 'cat ~/.local/state/hatch/connect-mcp.log')"
  in_ws 'git init -q -b main ~/work/app && cd ~/work/app && printf "one\ntwo\nthree\nfour\nfive\n" >list && git add -A &&
    git -c user.name=e2e -c user.email=e2e@localhost commit -qm first && sed -i s/one/ONE/ list'
  setup='mkdir -p ~/.local/bin && { echo \"#!/bin/sh\"; echo \"sed -i s/five/FIVE/ list\"; tail -n +2 .codex-stub; } >~/.local/bin/codex && chmod +x ~/.local/bin/codex'
  in_ws 'cat >~/work/app/.codex-stub' <crew/test/bin/codex
  expect_mcp "a template names the image a spawned machine runs" '"name":"spawned"' "$work/client" save_template \
    "{\"name\":\"spawned\",\"image\":\"$workspace_image\"}"
  if ! out=$(ws_tool spawn_agent "{\"template\":\"spawned\",\"name\":\"helper\",\"prompt\":\"spawned prompt\",\"harness\":\"codex\",\"size\":\"small\",\"directory\":\"work/app\",\"setup\":\"$setup\"}" 2>&1); then
    fail "spawn_agent: $out"
    return
  fi
  id=$(printf "%s\n" "$out" | jq -r .id)
  for _ in $(seq 60); do
    state=$(spawned_state "$id")
    case $state in succeeded | failed) break ;; esac
    sleep 2
  done
  [ "$state" = succeeded ] && pass "the spawned agent ran on its own machine" ||
    fail "the spawned task is $state: $(ws_tool get_task "{\"id\":\"$id\"}" 2>&1)"
  in_ws 'sed -i s/two/TWO/ ~/work/app/list'
  out=$(ws_tool collect_agent "{\"id\":\"$id\",\"delete\":true}" 2>&1 || true)
  printf "%s\n" "$out" | grep -q '"merged":true' && [ "$(in_ws 'tr "\n" , <~/work/app/list')" = ONE,TWO,three,four,FIVE, ] &&
    pass "collect_agent merges its work with the changes made meanwhile" || fail "collect_agent: $out; list: $(in_ws 'cat ~/work/app/list')"
  kubectl -n "$namespace" wait --for=delete sandbox/helper --timeout=60s >/dev/null 2>&1 &&
    pass "collect_agent deletes the machine" || fail "sandbox helper is still there"
}

prove_workspace_mcp() {
  step "prove an agent in a workspace drives the MCP server with the workspace's own key"
  ws_mcp=fanout
  quota_was=$(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.quota.workspaces}')
  kubectl -n "$namespace" patch user ada --type=merge -p '{"spec":{"quota":{"workspaces":6,"cpu":"16","memory":"32Gi"}}}' >/dev/null
  mcp "$work/client" create_workspace "{\"name\":\"$ws_mcp\",\"image\":\"$workspace_image\",\"size\":\"small\"}" >/dev/null
  expect_mcp "another user creates a workspace" '"name":"theirs-mcp"' "$work/other" create_workspace \
    "{\"name\":\"theirs-mcp\",\"image\":\"$workspace_image\",\"size\":\"small\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws_mcp" --timeout=180s >/dev/null
  CGO_ENABLED=0 GOOS=linux GOARCH=$(go env GOARCH) go build -o "$work/mcp-linux" ./test/e2e/mcp
  in_ws 'cat >~/mcp && chmod +x ~/mcp' <"$work/mcp-linux"
  in_ws 'test -r /etc/hatch/mcp/id_ed25519 && ! test -w /etc/hatch/mcp/id_ed25519' &&
    pass "the workspace's key is mounted read-only" || fail "the workspace's key is not mounted read-only"

  expect_ws_tool "list_workspaces from inside a workspace shows its owner's workspaces" "\"name\":\"$ws_mcp\"" list_workspaces
  if ws_tool list_workspaces 2>&1 | grep -q '"name":"theirs-mcp"'; then
    fail "a workspace's key lists another user's workspace"
  else
    pass "a workspace's key doesn't list another user's workspace"
  fi
  expect_ws_tool_refused "a workspace's key can't see another user's workspace" 'no workspace with that name' \
    get_workspace '{"name":"theirs-mcp"}'
  out=$(ws_tool get_quota 2>&1)
  printf "%s\n" "$out" | jq -e '.quota.workspaces == 6 and .used.workspaces >= 2' >/dev/null &&
    pass "get_quota from inside a workspace reports its owner's quota" || fail "get_quota from inside: $out"
  expect_ws_tool "create_workspace from inside a workspace makes one for its owner" '"name":"child"' create_workspace \
    "{\"name\":\"child\",\"image\":\"$workspace_image\",\"size\":\"small\"}"
  [ "$(sandbox_field child '{.metadata.labels.hatch\.harville\.dev/owner}')" = ada ] &&
    pass "the child workspace belongs to the owner" || fail "child owner: $(sandbox_field child '{.metadata.labels}')"
  expect_ws_tool_refused "a workspace can't delete itself" "can't delete itself" delete_workspace \
    "{\"name\":\"$ws_mcp\",\"confirm\":\"$ws_mcp\"}"
  kubectl -n "$namespace" logs deploy/hatch-api | grep -q "user=ada workspace=$ws_mcp\|\"user\":\"ada\",\"workspace\":\"$ws_mcp\"" &&
    pass "the API logs which workspace a session came from" || fail "no API log line names workspace $ws_mcp"

  step "prove a workspace's MCP key opens no workspace's sshd"
  kubectl -n "$namespace" wait --for=condition=Ready sandbox/child --timeout=180s >/dev/null
  for target in "$ws_mcp" child "$workspace" theirs-mcp; do
    if out=$(in_ws "ssh -o User=$target hatch-mcp true" 2>&1); then
      fail "the MCP key logs in to $target"
    elif echo "$out" | grep -q 'Permission denied'; then
      pass "the MCP key is refused for ssh $target@gateway"
    else
      fail "the MCP key is refused for ssh $target@gateway: $out"
    fi
  done
  expect_ws_tool "a workspace deletes a sibling" '"deleted":"child"' delete_workspace '{"name":"child","confirm":"child"}'

  prove_spawn

  step "prove rotating and deleting revoke the key"
  mcp_key_of "$ws_mcp" "$work/mcp-old"
  expect_mcp "the minted key reaches the MCP server through the gateway" "\"name\":\"$ws_mcp\"" "$work/mcp-old" list_workspaces
  scripts/rotate-mcp-key.sh "$namespace" "$ws_mcp" >/dev/null
  expect_mcp_refused "the old key is refused after rotation" 'Permission denied\|connect' "$work/mcp-old" list_workspaces
  for _ in $(seq 60); do
    ws_tool list_workspaces >/dev/null 2>&1 && break
    sleep 3
  done
  expect_ws_tool "the workspace uses the rotated key" "\"name\":\"$ws_mcp\"" list_workspaces
  mcp_key_of "$ws_mcp" "$work/mcp-new"
  expect_mcp "the rotated key reaches the MCP server through the gateway" "\"name\":\"$ws_mcp\"" "$work/mcp-new" list_workspaces
  mcp "$work/client" delete_workspace "{\"name\":\"$ws_mcp\",\"confirm\":\"$ws_mcp\"}" >/dev/null
  expect_mcp_refused "the key is refused once its workspace is deleted" 'Permission denied\|connect' "$work/mcp-new" list_workspaces
  for _ in $(seq 30); do
    kubectl -n "$namespace" get secret "hatch-mcp-$ws_mcp" >/dev/null 2>&1 || break
    sleep 2
  done
  kubectl -n "$namespace" get secret "hatch-mcp-$ws_mcp" >/dev/null 2>&1 &&
    fail "Secret hatch-mcp-$ws_mcp outlived its workspace" || pass "deleting the workspace deleted its key's Secret"

  step "prove admission confines MCP keys"
  if out=$(kubectl -n "$namespace" create --dry-run=server --as="system:serviceaccount:$namespace:hatch-api" \
    secret generic not-hatch --from-literal=X=1 2>&1); then
    fail "admission refuses the API creating another kind of Secret: it was admitted"
  elif echo "$out" | grep -q 'may create or change only'; then
    pass "admission refuses the API creating another kind of Secret"
  else
    fail "admission refuses the API creating another kind of Secret: $out"
  fi
  env_pod ada | sed -e 's/secretName: hatch-env-ada/secretName: hatch-mcp-dev/' -e 's/name: env-probe/name: mcp-probe/' |
    expect_admission_refuses "a pod no Sandbox owns that mounts a workspace's MCP key" 'hatch-mcp-<workspace>'
  mcp "$work/other" delete_workspace '{"name":"theirs-mcp","confirm":"theirs-mcp"}' >/dev/null
  kubectl -n "$namespace" patch user ada --type=merge \
    -p "{\"spec\":{\"quota\":{\"workspaces\":$quota_was,\"cpu\":\"8\",\"memory\":\"16Gi\"}}}" >/dev/null
}
