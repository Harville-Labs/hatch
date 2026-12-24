in_pod() {
  in_pod_name=$1
  shift
  kubectl -n "$namespace" exec "$in_pod_name" -- bash -c "$*"
}

connects() {
  in_pod "$1" "timeout 5 bash -c '</dev/tcp/$2/$3'" 2>/dev/null
}

expect_reachable() {
  if connects "$1" "$3" "$4"; then pass "$1 reaches $2"; else fail "$1 reaches $2 ($3:$4)"; fi
}

expect_unreachable() {
  if connects "$1" "$3" "$4"; then fail "$1 can't reach $2: it connected to $3:$4"; else pass "$1 can't reach $2"; fi
}

expect_admission_admits() {
  if out=$(kubectl -n "$namespace" create --dry-run=server -f - 2>&1); then pass "admission admits $1"; else fail "admission admits $1: $out"; fi
}

expect_admission_refuses() {
  name=$1
  policy=$2
  if out=$(kubectl -n "$namespace" create --dry-run=server -f - 2>&1); then
    fail "admission refuses $name: it was admitted"
  elif echo "$out" | grep -q "$policy"; then
    pass "admission refuses $name"
  else
    fail "admission refuses $name: $out"
  fi
}

copying_sandbox() {
  sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e '/runtimeClassName: kata/d' -e "s/^  name: .*/  name: copy/" examples/workspace.yaml |
    kubectl -n "$namespace" create --dry-run=client -o json -f - |
    jq --arg volume "$1" --arg kind "$2" --arg name "$3" '(.spec.volumeClaimTemplates[] | select(.metadata.name == $volume) | .spec.dataSource) =
      ({kind: $kind, name: $name} + if $kind == "VolumeSnapshot" then {apiGroup: "snapshot.storage.k8s.io"} else {} end)'
}

test_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: admission-probe, labels: {$1}}
spec:
  {$2, containers: [{name: c, image: $workspace_image, securityContext: {$3}}]}
POD
}

start_neighbors() {
  step "start a second workspace and an unlabeled control pod"
  sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e '/runtimeClassName: kata/d' \
    -e "s/^  name: $workspace\$/  name: $workspace-2/" examples/workspace.yaml | kubectl -n "$namespace" apply -f - >/dev/null
  kubectl -n "$namespace" apply -f - >/dev/null <<POD
apiVersion: v1
kind: Pod
metadata: {name: control}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: control
      image: $workspace_image
      command: [sleep, infinity]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
POD
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$workspace-2" --timeout=180s >/dev/null
  kubectl -n "$namespace" wait --for=condition=Ready pod/control --timeout=120s >/dev/null
  node=$(kubectl get nodes -o name | head -n 1 | cut -d/ -f2)
  api_ip=$(kubectl get service kubernetes -n default -o jsonpath='{.spec.clusterIP}')
  node_ip=$(kubectl get node "$node" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
}

prove_isolation() {
  docker exec "$node" ip addr replace 169.254.169.254/32 dev lo
  workspace_ip=$(kubectl -n "$namespace" get pod "$workspace" -o jsonpath='{.status.podIP}')

  step "prove network isolation"
  for target in "the Kubernetes API Service|$api_ip|443" "the API server on the node|$node_ip|6443" \
    "the metadata address|169.254.169.254|10250"; do
    IFS='|' read -r target_name target_ip target_port <<TARGET
$target
TARGET
    expect_reachable control "$target_name" "$target_ip" "$target_port"
    expect_unreachable "$workspace" "$target_name" "$target_ip" "$target_port"
  done
  api_pod_ip=$(kubectl -n "$namespace" get pod -l app.kubernetes.io/component=api -o jsonpath='{.items[0].status.podIP}')
  api_svc_ip=$(kubectl -n "$namespace" get service hatch-api -o jsonpath='{.spec.clusterIP}')
  for target in "the hatch API Service|$api_svc_ip|22" "the hatch API pod|$api_pod_ip|2222"; do
    IFS='|' read -r target_name target_ip target_port <<TARGET
$target
TARGET
    expect_reachable control "$target_name" "$target_ip" "$target_port"
    expect_unreachable "$workspace" "$target_name" "$target_ip" "$target_port"
  done
  expect_reachable "$workspace" "the gateway Service by its in-cluster name" "hatch-gateway.$namespace.svc.cluster.local" 22
  expect_unreachable "$workspace-2" "another workspace's sshd" "$workspace_ip" 2222
  expect_unreachable control "a workspace's sshd" "$workspace_ip" 2222
  in_pod "$workspace" 'nohup python3 -m http.server 8224 >/dev/null 2>&1 &'
  for _ in $(seq 10); do
    connects "$workspace" 127.0.0.1 8224 && break
    sleep 1
  done
  expect_unreachable "$workspace-2" "a login pod's port 8224 in another workspace" "$workspace_ip" 8224
  expect_unreachable control "a login pod's port 8224 in a workspace" "$workspace_ip" 8224
  in_pod "$workspace" 'pkill -f "http.server 8224"' || true
  expect_ok "a workspace resolves names and reaches the internet" in_pod "$workspace" \
    'getent hosts github.com >/dev/null && curl -sS -o /dev/null --max-time 15 https://github.com'

  step "prove pod security"
  if out=$(kubectl label --dry-run=server --overwrite namespace "$namespace" \
    pod-security.kubernetes.io/enforce=restricted 2>&1) && ! echo "$out" | grep -qi warning; then
    pass "every pod in the namespace meets the restricted profile"
  else
    fail "every pod in the namespace meets the restricted profile: $out"
  fi

  step "prove admission policies"
  workspace_label='hatch.harville.dev/workspace: "true"'
  pods=hatch-workspace-pods
  test_pod "$workspace_label" 'automountServiceAccountToken: false' '' | expect_admission_admits "a compliant workspace pod"
  copying_sandbox home VolumeSnapshot hatch-cp-ada.ready | expect_admission_admits "a workspace of ada's from her own checkpoint"
  copied="only from a checkpoint of its own user"
  copying_sandbox home VolumeSnapshot hatch-cp-other.ready | expect_admission_refuses "a workspace of ada's from another user's checkpoint" "$copied"
  copying_sandbox home VolumeSnapshot hatch-cp-ada-2.ready | expect_admission_refuses "a workspace of ada's from the checkpoint of a user whose name starts with hers" "$copied"
  copying_sandbox home VolumeSnapshot hatch-cp-other.ready |
    jq 'del(.metadata.labels["hatch.harville.dev/workspace"]) | .spec.operatingMode = "Suspended"' | kubectl -n "$namespace" create -f - >/dev/null
  if out=$(kubectl -n "$namespace" label sandbox copy hatch.harville.dev/workspace=true \
    --as="system:serviceaccount:$namespace:hatch-api" --dry-run=server 2>&1); then
    fail "admission refuses the API a relabel that gives ada another user's checkpoint: it was admitted"
  elif echo "$out" | grep -q "$copied"; then
    pass "admission refuses the API a relabel that gives ada another user's checkpoint"
  else
    fail "admission refuses the API a relabel that gives ada another user's checkpoint: $out"
  fi
  kubectl -n "$namespace" delete sandbox copy --wait=false >/dev/null
  copying_sandbox home PersistentVolumeClaim home-dev | expect_admission_refuses "a workspace copied straight from another volume" "$copied"
  test_pod "$workspace_label" 'automountServiceAccountToken: true' '' | expect_admission_refuses "a workspace pod with a ServiceAccount token" $pods
  test_pod "$workspace_label" 'automountServiceAccountToken: false' 'privileged: true' | expect_admission_refuses "a privileged workspace pod" $pods
  test_pod "$workspace_label" 'automountServiceAccountToken: false, hostNetwork: true' '' | expect_admission_refuses "a workspace pod on the host network" $pods
  test_pod "$workspace_label" 'automountServiceAccountToken: false, hostPID: true' '' | expect_admission_refuses "a workspace pod in the host PID namespace" $pods
  test_pod "$workspace_label" 'automountServiceAccountToken: false, volumes: [{name: h, hostPath: {path: /}}]' '' |
    expect_admission_refuses "a workspace pod with a hostPath volume" $pods
  test_pod 'app: other' 'automountServiceAccountToken: true' 'privileged: true' | expect_admission_refuses "a privileged pod without the workspace label" $pods
  sed -e "/^    metadata:/,/^    spec:/{/^    spec:/!d;}" -e "s/^  name: $workspace\$/  name: unlabeled/" examples/workspace.yaml |
    expect_admission_refuses "a workspace Sandbox whose pod template lacks the workspace label" hatch-workspace-sandboxes
}

prove_vm_runtime_policy() {
  step "prove admission with a VM RuntimeClass configured"
  kubectl apply -f - >/dev/null <<RC
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata: {name: kata}
handler: kata
RC
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set isolation.runtimeClassName=kata --wait --timeout 120s >/dev/null
  workspace_label='hatch.harville.dev/workspace: "true"'
  for _ in $(seq 30); do
    test_pod "$workspace_label" 'automountServiceAccountToken: false' '' |
      kubectl -n "$namespace" create --dry-run=server -f - >/dev/null 2>&1 || break
    sleep 1
  done
  test_pod "$workspace_label" 'automountServiceAccountToken: false, runtimeClassName: kata' 'privileged: true' |
    expect_admission_admits "a privileged workspace pod under the VM runtime"
  test_pod "$workspace_label" 'automountServiceAccountToken: false' '' |
    expect_admission_refuses "a workspace pod without the VM runtime" hatch-workspace-pods
}
