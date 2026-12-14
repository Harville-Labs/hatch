# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves arch: get_quota lists the kind node's own architecture, a workspace pinned to it runs on
# that node, and a workspace pinned to the other is refused at once, with no Sandbox made. A Node object of the other
# architecture with no kubelet behind it never becomes ready, so it stays unoffered; cordoning the real node takes its
# architecture away too.

prove_arch() {
  step "prove arch"
  ssh-keygen -q -t ed25519 -N '' -C lin -f "$work/lin"
  user lin "$work/lin.pub"
  node=$(kubectl get nodes -o jsonpath='{.items[0].metadata.name}')
  arch=$(kubectl get node "$node" -o jsonpath='{.metadata.labels.kubernetes\.io/arch}')
  case $arch in
    amd64) other=arm64 ;;
    *) other=amd64 ;;
  esac
  kubectl apply -f - >/dev/null <<NODE
apiVersion: v1
kind: Node
metadata: {name: e2e-$other, labels: {kubernetes.io/arch: $other, kubernetes.io/os: linux}}
NODE

  quota=$(mcp "$work/lin" get_quota 2>&1)
  printf "%s\n" "$quota" | jq -e --arg a "$arch" '.architectures == [$a]' >/dev/null &&
    pass "get_quota lists only $arch, the architecture of the ready node" || fail "get_quota: $quota"
  expect_mcp_refused "a workspace pinned to $other, whose only node isn't ready, is refused" \
    "$other: no node that can run workspaces has that architecture; pick $arch" \
    "$work/lin" create_workspace "{\"name\":\"far\",\"image\":\"$workspace_image\",\"arch\":\"$other\"}"
  kubectl -n "$namespace" get sandbox far >/dev/null 2>&1 && fail "the refused create left Sandbox far" ||
    pass "the refused create made no Sandbox"
  expect_mcp_refused "an unknown arch is refused with the allowed ones" 'use amd64 or arm64' \
    "$work/lin" create_workspace "{\"name\":\"odd\",\"image\":\"$workspace_image\",\"arch\":\"x86_64\"}"

  expect_mcp "create_workspace pins a workspace to $arch" "\"arch\":\"$arch\"" "$work/lin" create_workspace \
    "{\"name\":\"near\",\"image\":\"$workspace_image\",\"arch\":\"$arch\"}"
  if kubectl -n "$namespace" wait --for=condition=Ready sandbox/near --timeout=180s >/dev/null; then
    pass "the workspace pinned to $arch runs"
  else
    fail "the workspace pinned to $arch runs: $(kubectl -n "$namespace" get events --field-selector involvedObject.name=near -o jsonpath='{.items[*].message}')"
  fi
  selector=$(kubectl -n "$namespace" get pod near -o jsonpath='{.spec.nodeSelector.kubernetes\.io/arch} {.spec.nodeName}')
  [ "$selector" = "$arch $node" ] && pass "its pod selects kubernetes.io/arch=$arch and runs on $node" ||
    fail "pod nodeSelector and node: $selector"
  expect_mcp "get_workspace shows the arch" "\"arch\":\"$arch\"" "$work/lin" get_workspace '{"name":"near"}'

  kubectl cordon "$node" >/dev/null
  quota=$(mcp "$work/lin" get_quota 2>&1)
  kubectl uncordon "$node" >/dev/null
  printf "%s\n" "$quota" | jq -e '.architectures == []' >/dev/null &&
    pass "get_quota lists no architecture while the only node is cordoned" || fail "get_quota while cordoned: $quota"

  mcp "$work/lin" delete_workspace '{"name":"near","confirm":"near"}' >/dev/null
  kubectl delete node "e2e-$other" >/dev/null
}
