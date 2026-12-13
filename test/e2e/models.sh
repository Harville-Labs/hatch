# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after isolation.sh and agents.sh. Proves isolation.modelEndpoints opens the workspace
# NetworkPolicy to the listed model servers on the listed ports only: by pod selector for one in the cluster and
# by CIDR for one outside it. OpenCode in the workspace then answers from the in-cluster stand-in, with the API
# key from the owner's hatch-env Secret.

model_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: $1, namespace: e2e-models, labels: {app: $1}}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: server
      image: $workspace_image
      command: [bash, -c, 'python3 /standin/openai-standin.py 8001 stand-in & exec python3 /standin/openai-standin.py 8000 stand-in "\$KEY"']
      env: [{name: KEY, value: "$env_value"}]
      volumeMounts: [{name: standin, mountPath: /standin}]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
  volumes: [{name: standin, configMap: {name: openai-standin}}]
---
apiVersion: v1
kind: Service
metadata: {name: $1, namespace: e2e-models}
spec: {selector: {app: $1}, ports: [{name: api, port: 8000}, {name: other, port: 8001}]}
POD
}

prove_model_endpoints() {
  step "prove isolation.modelEndpoints opens only the listed model servers and ports"
  kubectl create namespace e2e-models >/dev/null
  kubectl -n e2e-models create configmap openai-standin --from-file=test/e2e/openai-standin.py >/dev/null
  for pod in model-selected model-lan model-denied; do model_pod "$pod" | kubectl apply -f - >/dev/null; done
  kubectl -n e2e-models wait --for=condition=Ready pod --all --timeout=120s >/dev/null
  selected=model-selected.e2e-models.svc.cluster.local
  lan_ip=$(kubectl -n e2e-models get pod model-lan -o jsonpath='{.status.podIP}')
  denied_ip=$(kubectl -n e2e-models get pod model-denied -o jsonpath='{.status.podIP}')
  expect_unreachable "$workspace" "a model server before it is listed" "$selected" 8000

  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 120s -f - >/dev/null <<VALUES
isolation:
  modelEndpoints:
    - namespace: e2e-models
      podLabels: {app: model-selected}
      ports: [8000]
    - cidr: $lan_ip/32
      ports: [8000]
VALUES
  for _ in $(seq 30); do connects "$workspace" "$selected" 8000 && break; sleep 1; done
  expect_reachable "$workspace" "a model server listed by pod labels" "$selected" 8000
  expect_reachable "$workspace" "a model server listed by CIDR" "$lan_ip" 8000
  expect_unreachable "$workspace" "a listed model server on an unlisted port" "$selected" 8001
  expect_unreachable "$workspace" "a listed CIDR on an unlisted port" "$lan_ip" 8001
  expect_reachable control "the unlisted model server" "$denied_ip" 8000
  expect_unreachable "$workspace" "the unlisted model server" "$denied_ip" 8000
  expect_unreachable "$workspace" "the Kubernetes API Service" "$api_ip" 443

  client "$work/client" 'mkdir -p ~/.config/opencode && cat >~/.config/opencode/opencode.json' <<CONFIG
{
  "\$schema": "https://opencode.ai/config.json",
  "providers": {
    "e2e": {
      "env": ["E2E_PROVIDER_KEY"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {"baseURL": "http://$selected:8000/v1"},
      "models": {"stand-in": {}}
    }
  },
  "model": "e2e/stand-in"
}
CONFIG
  expect_ok "OpenCode lists the model server's model" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $workspace@127.0.0.1 'timeout 120 opencode models --standalone' | grep -qx e2e/stand-in"
  expect_ok "OpenCode answers from the model server with the owner's API key" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $workspace@127.0.0.1 'cd && timeout 120 opencode run --standalone hi' 2>&1 | grep -q 'hello from the stand-in model server'"

  client "$work/client" 'rm -rf ~/.config/opencode' >/dev/null 2>&1 || true
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set-json 'isolation.modelEndpoints=[]' --wait --timeout 120s >/dev/null
  kubectl delete namespace e2e-models --wait=false >/dev/null
}
