# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after docker.sh, which leaves isolation.runtimeClassName at e2e-vm. Proves GPU sizes: admission
# allows a GPU RuntimeClass only for pods that request a GPU and keeps privileged containers out of a runc one, the
# default RuntimeClass still holds for every other workspace, and a GPU workspace schedules and counts against the
# User's gpu quota.
#
# kind has no GPU. The node advertises a fake nvidia.com/gpu through a node status patch, as Kubernetes documents for
# extended resources, and RuntimeClass e2e-gpu is plain runc standing in for the NVIDIA runtime. Nothing here touches
# a real GPU.

gpu_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: gpu-probe, labels: {$1}}
spec:
  automountServiceAccountToken: false
  ${2:+runtimeClassName: $2}
  containers: [{name: c, image: $workspace_image, resources: {limits: {$3}}, securityContext: {$4}}]
POD
}

prove_gpu() {
  step "prove GPU sizes (the node's nvidia.com/gpu is a fake extended resource; e2e-gpu is runc: test stand-ins)"
  for node in $(kubectl get nodes -o name); do
    kubectl patch "$node" --subresource=status --type=json \
      -p '[{"op":"add","path":"/status/capacity/nvidia.com~1gpu","value":"2"}]' >/dev/null
  done
  kubectl apply -f - >/dev/null <<RC
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata: {name: e2e-gpu}
handler: runc
RC
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set 'isolation.runcGPURuntimeClassNames={e2e-gpu}' --set isolation.allowRuncGPU=true \
    --set-json 'workspaces.sizes.gpu={"cpu":"500m","memory":"1Gi","gpu":1,"runtimeClassName":"e2e-gpu"}' >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null

  workspace_label='hatch.harville.dev/workspace: "true"'
  for _ in $(seq 30); do
    gpu_pod "$workspace_label" e2e-gpu 'nvidia.com/gpu: 1' '' |
      kubectl -n "$namespace" create --dry-run=server -f - >/dev/null 2>&1 && break
    sleep 1
  done
  pods=hatch-workspace-pods
  gpu_pod "$workspace_label" e2e-gpu 'nvidia.com/gpu: 1' '' | expect_admission_admits "a GPU workspace pod under the GPU RuntimeClass"
  gpu_pod "$workspace_label" e2e-gpu 'cpu: 1' '' | expect_admission_refuses "a workspace pod without a GPU under the GPU RuntimeClass" $pods
  gpu_pod 'app: other' e2e-gpu 'cpu: 1' '' | expect_admission_refuses "any pod without a GPU under the GPU RuntimeClass" $pods
  gpu_pod "$workspace_label" e2e-gpu 'nvidia.com/gpu: 1' 'privileged: true' |
    expect_admission_refuses "a privileged GPU pod under the runc GPU RuntimeClass" $pods
  gpu_pod "$workspace_label" e2e-vm 'cpu: 1' '' | expect_admission_admits "a workspace pod without a GPU under the default RuntimeClass"
  gpu_pod "$workspace_label" '' 'nvidia.com/gpu: 1' '' | expect_admission_refuses "a GPU workspace pod with no RuntimeClass" $pods

  ssh-keygen -q -t ed25519 -N '' -C grace -f "$work/grace"
  user grace "$work/grace.pub"
  expect_mcp_refused "a User without a gpu quota can't create a GPU workspace" 'gpu would total 1, above the quota of 0' \
    "$work/grace" create_workspace "{\"name\":\"train\",\"image\":\"$workspace_image\",\"size\":\"gpu\"}"
  kubectl -n "$namespace" patch user grace --type=merge -p '{"spec":{"quota":{"gpu":1}}}' >/dev/null
  expect_mcp_refused "Docker on the runc GPU size is refused" 'RuntimeClass e2e-gpu runs on the node' \
    "$work/grace" create_workspace "{\"name\":\"train\",\"image\":\"$workspace_image\",\"size\":\"gpu\",\"docker\":true}"
  expect_mcp "create_workspace makes a GPU workspace" '"gpu":1' "$work/grace" create_workspace \
    "{\"name\":\"train\",\"image\":\"$workspace_image\",\"size\":\"gpu\"}"
  if kubectl -n "$namespace" wait --for=condition=Ready sandbox/train --timeout=180s >/dev/null; then
    pass "the GPU workspace schedules on the node that advertises a GPU"
  else
    fail "the GPU workspace schedules: $(kubectl -n "$namespace" get events --field-selector involvedObject.name=train -o jsonpath='{.items[*].message}')"
  fi
  pod=$(kubectl -n "$namespace" get pod train -o json)
  printf "%s\n" "$pod" | jq -e '.spec.runtimeClassName == "e2e-gpu" and
    (.spec.containers[] | select(.name == "workspace") | .resources.limits["nvidia.com/gpu"] == "1")' >/dev/null &&
    pass "the GPU workspace's pod runs under the GPU RuntimeClass with one GPU" ||
    fail "GPU pod: $(printf "%s\n" "$pod" | jq -c '{runtimeClassName: .spec.runtimeClassName, resources: [.spec.containers[].resources]}')"
  quota=$(mcp "$work/grace" get_quota 2>&1)
  printf "%s\n" "$quota" | jq -e '.quota.gpu == 1 and .used.gpu == 1' >/dev/null &&
    pass "get_quota counts the GPU" || fail "get_quota: $quota"
  expect_mcp_refused "a second GPU workspace is over the gpu quota" 'gpu would total 2, above the quota of 1' \
    "$work/grace" create_workspace "{\"name\":\"more\",\"image\":\"$workspace_image\",\"size\":\"gpu\"}"
  mcp "$work/grace" delete_workspace '{"name":"train","confirm":"train"}' >/dev/null
}
