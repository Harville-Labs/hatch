egress_domain=e2e-egress.svc.cluster.local

egress_standin() {
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj "/CN=e2e hosts" \
    -keyout "$work/hosts-ca.key" -out "$work/hosts-ca.crt" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=stand-in" -keyout "$work/standin.key" -out "$work/standin.csr" 2>/dev/null
  echo "subjectAltName=DNS:*.$egress_domain" >"$work/standin.ext"
  openssl x509 -req -in "$work/standin.csr" -CA "$work/hosts-ca.crt" -CAkey "$work/hosts-ca.key" -CAcreateserial -days 2 \
    -extfile "$work/standin.ext" -out "$work/standin.crt" 2>/dev/null
  kubectl create namespace e2e-egress >/dev/null
  kubectl -n e2e-egress create secret tls standin --cert="$work/standin.crt" --key="$work/standin.key" >/dev/null
  kubectl -n e2e-egress create configmap standin --from-file=test/e2e/egress-standin.py >/dev/null
  kubectl -n "$namespace" create configmap e2e-hosts-ca --from-file=ca.crt="$work/hosts-ca.crt" >/dev/null
  kubectl apply -f - >/dev/null <<PODS
apiVersion: v1
kind: Pod
metadata: {name: standin, namespace: e2e-egress, labels: {app: standin}}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, fsGroup: 1000, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: server
      image: $workspace_image
      command: [python3, /standin/egress-standin.py]
      readinessProbe: {tcpSocket: {port: 8443}}
      volumeMounts: [{name: standin, mountPath: /standin}, {name: tls, mountPath: /standin-tls}]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
  volumes: [{name: standin, configMap: {name: standin}}, {name: tls, secret: {secretName: standin, defaultMode: 0440}}]
---
apiVersion: v1
kind: Service
metadata: {name: api, namespace: e2e-egress}
spec: {selector: {app: standin}, ports: [{port: 443, targetPort: 8443}]}
---
apiVersion: v1
kind: Service
metadata: {name: plain, namespace: e2e-egress}
spec: {selector: {app: standin}, ports: [{port: 443, targetPort: 8443}]}
---
apiVersion: v1
kind: Service
metadata: {name: unlisted, namespace: e2e-egress}
spec: {selector: {app: standin}, ports: [{port: 443, targetPort: 8443}]}
PODS
  kubectl -n e2e-egress wait --for=condition=Ready pod/standin --timeout=120s >/dev/null
}

egress_ssh() {
  ssh_as "$work/client" "$egress_ws" "$@"
}

expect_egress_refused() {
  if out=$(egress_ssh "curl -sS --max-time 20 https://$2/" 2>&1); then
    fail "$1 is refused: it answered $out"
  elif echo "$out" | grep -q 'response 403' && kubectl -n "$namespace" logs deploy/hatch-egress --tail=20 | grep "\"target\":\"$2:443\"" | grep -q "$3"; then
    pass "$1 is refused"
  else
    fail "$1 is refused: $out"
  fi
}

await_api() {
  for _ in $(seq 30); do
    mcp "$work/client" list_workspaces >/dev/null 2>&1 && break
    sleep 1
  done
}

prove_egress() {
  step "prove a limited workspace reaches only its domains, through the egress proxy"
  egress_ws=limited
  egress_key="e2e-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
  egress_standin
  scripts/create-egress-ca.sh "$namespace" >/dev/null
  kubectl -n "$namespace" create secret generic hatch-egress-secrets --from-literal=standin="
host: api.$egress_domain
header: X-Api-Key
value: $egress_key
users: [ada]
" >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s -f - >/dev/null <<VALUES
egress:
  enabled: true
  image: {tag: "$tag", pullPolicy: Never}
  internalHosts: ["api.$egress_domain:443", "plain.$egress_domain:443"]
  trustedCAConfigMap: e2e-hosts-ca
VALUES
  quota_was=$(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.quota}')
  kubectl -n "$namespace" patch user ada --type=merge -p '{"spec":{"quota":{"workspaces":8,"cpu":"16","memory":"32Gi"}}}' >/dev/null
  await_api
  expect_mcp "create_workspace takes an allow list" "\"allow\":\[" "$work/client" create_workspace \
    "{\"name\":\"$egress_ws\",\"image\":\"$workspace_image\",\"size\":\"small\",\"egress\":{\"allow\":[\"*.$egress_domain\",\"kubernetes.default.svc.cluster.local\"]}}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$egress_ws" --timeout=180s >/dev/null

  expect_ok "an allowed host answers through the proxy, with its own certificate" egress_ssh \
    "curl -sS --max-time 20 --cacert /dev/stdin https://plain.$egress_domain/plain | grep -qx 'stand-in answered'" <"$work/hosts-ca.crt"
  expect_egress_refused "a domain off the list" example.com "isn't on this workspace's egress allow list"
  expect_egress_refused "an allowed name with a cluster address" kubernetes.default.svc.cluster.local "resolves to a private"

  step "prove ignoring the proxy gains a limited workspace nothing"
  standin_ip=$(kubectl -n e2e-egress get pod standin -o jsonpath='{.status.podIP}')
  api_ip=$(kubectl get service kubernetes -n default -o jsonpath='{.spec.clusterIP}')
  dns_ip=$(kubectl -n kube-system get service kube-dns -o jsonpath='{.spec.clusterIP}')
  expect_reachable control "the stand-in" "$standin_ip" 8443
  expect_unreachable "$egress_ws" "the allowed stand-in directly" "$standin_ip" 8443
  expect_unreachable "$egress_ws" "the internet directly" 1.1.1.1 443
  expect_unreachable "$egress_ws" "the Kubernetes API Service" "$api_ip" 443
  expect_reachable control "the cluster's DNS" "$dns_ip" 53
  expect_unreachable "$egress_ws" "the cluster's DNS" "$dns_ip" 53
  proxy_ip=$(kubectl -n "$namespace" get service hatch-egress -o jsonpath='{.spec.clusterIP}')
  expect_unreachable control "the egress proxy from outside a workspace" "$proxy_ip" 3128
  expect_unreachable "$workspace" "the egress proxy from a workspace without an allow list" "$proxy_ip" 3128

  step "prove no container of a limited workspace starts before its NetworkPolicy holds"
  kubectl -n "$namespace" get sandbox "$egress_ws" -o json | jq '.spec.podTemplate.spec as $pod | {
    apiVersion: "v1", kind: "Pod", metadata: {name: "ungated"},
    spec: {automountServiceAccountToken: false, securityContext: $pod.securityContext, initContainers: $pod.initContainers,
      containers: [$pod.initContainers[0] + {name: "later", command: ["true"]}]}}' | kubectl -n "$namespace" apply -f - >/dev/null
  for _ in $(seq 30); do
    gate_log=$(kubectl -n "$namespace" logs ungated -c egress-gate 2>/dev/null || true)
    [ "$(echo "$gate_log" | grep -c 'waiting for the cluster')" -ge 5 ] && break
    sleep 1
  done
  later=$(kubectl -n "$namespace" get pod ungated -o jsonpath='{.status.containerStatuses[0].state.waiting.reason}')
  if [ "$later" = PodInitializing ] && echo "$gate_log" | grep -q 'waiting for the cluster'; then
    pass "the same pod without the policy's label starts no container"
  else
    fail "the same pod without the policy's label starts no container: '$later', gate says: $gate_log"
  fi
  kubectl -n "$namespace" delete pod ungated --wait=false --grace-period=1 >/dev/null
  gated=$(kubectl -n "$namespace" get pod "$egress_ws" -o jsonpath='{.status.initContainerStatuses[0].name} {.status.initContainerStatuses[0].state.terminated.exitCode}')
  [ "$gated" = "egress-gate 0" ] && pass "the limited workspace's gate opened first" || fail "the limited workspace's gate opened first: $gated"

  step "prove a secret reaches its host and never the workspace"
  expect_ok "a request to the secret's host succeeds with the workspace's own trust settings" egress_ssh \
    "curl -sS --max-time 20 -H 'X-Api-Key: forged' https://api.$egress_domain/curl | grep -qx 'stand-in answered'"
  expect_ok "Python trusts the proxy's CA too" egress_ssh \
    "python3 -c 'import urllib.request; urllib.request.urlopen(\"https://api.$egress_domain/python\", timeout=20)'"
  expect_ok "Node.js uses the proxy and trusts its CA too" egress_ssh \
    "node -e 'fetch(\"https://api.$egress_domain/node\").then(r => process.exit(r.ok ? 0 : 1), e => { console.error(e); process.exit(1) })'"
  seen=$(kubectl -n e2e-egress logs standin)
  for path in curl python node; do
    echo "$seen" | grep -qx "/$path key: $egress_key" && pass "the stand-in got the secret from $path" || fail "the stand-in got from $path: $(echo "$seen" | grep "^/$path")"
  done
  echo "$seen" | grep -qx "/plain key: None" && pass "a host without a secret got none" || fail "a host without a secret got: $seen"
  if in_pod "$egress_ws" "env; cat /proc/[0-9]*/environ; grep -rs -- $egress_key /home /etc /run /tmp" 2>/dev/null | grep -aq "$egress_key"; then
    fail "the secret is inside the workspace"
  else
    pass "the secret is nowhere in the workspace"
  fi
  if kubectl -n "$namespace" logs deploy/hatch-egress | grep -q "$egress_key"; then fail "the proxy logged the secret"; else pass "the proxy's log doesn't hold the secret"; fi
  test_pod 'hatch.harville.dev/workspace: "true"' 'automountServiceAccountToken: false, volumes: [{name: s, secret: {secretName: hatch-egress-secrets}}]' '' |
    expect_admission_refuses "a workspace pod that mounts the proxy's secrets" 'hatch-egress-'

  step "prove a limited workspace can't loosen its limit, and its owner can change it"
  CGO_ENABLED=0 GOOS=linux GOARCH=$(go env GOARCH) go build -o "$work/mcp-linux" ./test/e2e/mcp
  egress_ssh 'cat >~/mcp && chmod +x ~/mcp' <"$work/mcp-linux"
  ws_mcp=$egress_ws
  expect_ws_tool "it still reaches the hatch MCP server" "\"name\":\"$egress_ws\"" list_workspaces
  expect_ws_tool_refused "it can't change its own egress" 'only read, sleep, wake and reconnect' update_workspace "{\"name\":\"$egress_ws\",\"egress\":{\"unlimited\":true}}"
  expect_ws_tool_refused "it can't create a workspace without a limit" 'only read, sleep, wake and reconnect' create_workspace '{"name":"escape"}'
  pod_uid=$(kubectl -n "$namespace" get pod "$egress_ws" -o jsonpath='{.metadata.uid}')
  mcp "$work/client" update_workspace "{\"name\":\"$egress_ws\",\"egress\":{\"allow\":[\"api.$egress_domain\"]}}" >/dev/null
  sleep 3
  expect_egress_refused "a domain taken off the list" "plain.$egress_domain" "isn't on this workspace's egress allow list"
  [ "$(kubectl -n "$namespace" get pod "$egress_ws" -o jsonpath='{.metadata.uid}')" = "$pod_uid" ] &&
    pass "a new allow list restarts nothing" || fail "a new allow list restarted the pod"
  mcp "$work/client" update_workspace "{\"name\":\"$egress_ws\",\"egress\":{\"unlimited\":true}}" >/dev/null
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$egress_ws" --timeout=180s >/dev/null
  expect_reachable "$egress_ws" "the cluster's DNS once its owner lifts the limit" "$dns_ip" 53

  step "prove egress.ceiling holds every workspace"
  expect_reachable "$workspace" "the cluster's DNS before the ceiling" "$dns_ip" 53
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set "egress.ceiling={*.$egress_domain}" --wait --timeout 180s >/dev/null
  for _ in $(seq 30); do
    connects "$workspace" "$dns_ip" 53 || break
    sleep 1
  done
  expect_unreachable "$workspace" "the cluster's DNS under the ceiling, though it has no allow list" "$dns_ip" 53
  await_api
  expect_mcp_refused "its owner can't lift the ceiling" 'egress.ceiling limits every workspace' "$work/client" update_workspace \
    "{\"name\":\"$egress_ws\",\"egress\":{\"unlimited\":true}}"

  mcp "$work/client" delete_workspace "{\"name\":\"$egress_ws\",\"confirm\":\"$egress_ws\"}" >/dev/null
  kubectl -n "$namespace" patch user ada --type=merge -p "{\"spec\":{\"quota\":$quota_was}}" >/dev/null
  kubectl delete namespace e2e-egress --wait=false >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set egress.enabled=false --wait --timeout 180s >/dev/null
  await_api
}
