prove_preflight() {
  step "prove the preflight check"
  if out=$(scripts/preflight.sh --allow-runc 2>&1); then
    pass "scripts/preflight.sh passes on a cluster that can run hatch"
  else
    fail "scripts/preflight.sh --allow-runc: $out"
  fi

  kubectl apply -f - >/dev/null <<RC
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata: {name: e2e-shared-kernel}
handler: runc
RC
  if out=$(scripts/preflight.sh --runtime-class e2e-shared-kernel --json 2>/dev/null); then
    fail "scripts/preflight.sh passed a RuntimeClass that shares the node's kernel: $out"
  elif printf "%s\n" "$out" | jq -e '.result == "fail" and ([.checks[] | select(.status == "fail") | .check] == ["runtime-boot"])' >/dev/null; then
    pass "scripts/preflight.sh fails only a RuntimeClass that shares the node's kernel"
  else
    fail "scripts/preflight.sh --runtime-class e2e-shared-kernel: $out"
  fi
  kubectl delete runtimeclass e2e-shared-kernel >/dev/null

  left=$(kubectl get namespaces -l app.kubernetes.io/name=hatch-preflight -o name)
  [ -z "$left" ] && pass "scripts/preflight.sh leaves no namespace behind" || fail "scripts/preflight.sh left $left"
}
