#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."

cluster=${HATCH_E2E_CLUSTER:-hatch-e2e}
port=${HATCH_E2E_PORT:-2223}
kind=${KIND:-kind}
agent_sandbox=https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.14
namespace=hatch
workspace=dev
tag=${HATCH_E2E_TAG:-e2e}
group=${HATCH_E2E_GROUP:-all}
case $group in
(all | gateway | web | lifecycle) ;;
(*) echo "error: HATCH_E2E_GROUP is $group; use all, gateway, web or lifecycle" >&2 && exit 2 ;;
esac
gateway_image=ghcr.io/harville-labs/hatch/gateway:$tag
api_image=ghcr.io/harville-labs/hatch/api:$tag
workspace_image=ghcr.io/harville-labs/hatch/workspace:$tag
desktop_image=ghcr.io/harville-labs/hatch/desktop:$tag
egress_image=ghcr.io/harville-labs/hatch/egress:$tag
docker_image=ghcr.io/harville-labs/hatch/docker:$tag
work=$(mktemp -d)
forward=
cleanup() {
  status=$?
  for pid in $forward; do
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  done
  if [ "$status" != 0 ]; then
    kubectl -n "$namespace" get sandbox,pod,pvc -o wide >&2 || true
    kubectl -n "$namespace" logs deploy/hatch-gateway --tail=50 >&2 || true
    kubectl -n "$namespace" logs deploy/hatch-api --tail=50 >&2 || true
    kubectl -n "$namespace" logs deploy/hatch-idler --tail=50 >&2 || true
    kubectl -n "$namespace" logs deploy/hatch-egress --tail=50 >&2 || true
    kubectl -n "$namespace" logs "$workspace" --tail=50 >&2 || true
    kubectl -n "$namespace" logs dev-desktop --all-containers --tail=50 >&2 || true
  fi
  if [ "${HATCH_E2E_KEEP:-}" != 1 ]; then
    detach_docker_disk
    "$kind" delete cluster --name "$cluster" >/dev/null 2>&1 || true
    docker rm -f "$git_server" >/dev/null 2>&1 || true
    stop_registry
  fi
  rm -rf "$work"
}
trap cleanup EXIT

step() { echo "--- $1"; }
in_group() { [ "$group" = all ] || [ "$group" = "$1" ]; }
. test/checks.sh
. test/e2e/preflight.sh
. test/e2e/isolation.sh
. test/e2e/docker.sh
. test/e2e/gpu.sh
. test/e2e/desktop.sh
. test/e2e/mcp.sh
. test/e2e/resize.sh
. test/e2e/arch.sh
. test/e2e/computers.sh
. test/e2e/http.sh
. test/e2e/web.sh
. test/e2e/ci.sh
. test/e2e/operator.sh
. test/e2e/tasks.sh
. test/e2e/idle.sh
. test/e2e/build.sh
. test/e2e/templates.sh
. test/e2e/follow.sh
. test/e2e/agents.sh
. test/e2e/models.sh
. test/e2e/modelservers.sh
. test/e2e/env.sh
. test/e2e/metrics.sh
. test/e2e/workspace-mcp.sh
. test/e2e/logins.sh
. test/e2e/egress.sh

step "build images"
[ "${HATCH_E2E_SKIP_BUILD:-}" = 1 ] || TAGS=$tag docker buildx bake --load --progress=quiet
docker tag "$workspace_image" "${workspace_image%:*}:$tag-next"
go build -o "$work/mcp" ./test/e2e/mcp

step "create kind cluster $cluster"
"$kind" get clusters 2>/dev/null | grep -qx "$cluster" || "$kind" create cluster --name "$cluster" --config test/e2e/kind.yaml --wait 120s
kubectl config use-context "kind-$cluster" >/dev/null
"$kind" load docker-image --name "$cluster" "$gateway_image" "$api_image" "$egress_image" "$workspace_image" "${workspace_image%:*}:$tag-next" "$desktop_image" "$docker_image"

step "install agent-sandbox"
kubectl apply --server-side -f "$agent_sandbox/sandbox.yaml" -f "$agent_sandbox/extensions.yaml" >/dev/null
kubectl -n agent-sandbox-system rollout status deploy/agent-sandbox-controller --timeout=180s

if in_group gateway; then prove_preflight; fi

step "install the chart"
kubectl create namespace "$namespace" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl -n "$namespace" get secret hatch-gateway-keys >/dev/null 2>&1 || scripts/create-keys.sh "$namespace" >/dev/null
helm upgrade --install hatch charts/hatch -n "$namespace" --wait --timeout 180s \
  --set gateway.image.tag="$tag" --set gateway.image.pullPolicy=Never --set api.image.tag="$tag" --set api.image.pullPolicy=Never \
  --set isolation.runtimeClassName= --set isolation.allowRunc=true --set idler.interval=5s --set idler.updateAfter=20s --set logging.format=json >/dev/null

step "create workspace $workspace"
ssh-keygen -q -t ed25519 -N '' -C e2e -f "$work/client"
ssh-keygen -q -t ed25519 -N '' -C stranger -f "$work/stranger"
ssh-keygen -q -t ed25519 -N '' -C other -f "$work/other"
user() {
  sed -e "s/name: ada/name: $1/" -e "s#- ssh-ed25519 .*#- $(cat "$2")#" examples/user.yaml | kubectl -n "$namespace" apply -f - >/dev/null
}
user ada "$work/client.pub"
env_value=e2e-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
kubectl -n "$namespace" create secret generic hatch-env-ada --from-literal=E2E_PROVIDER_KEY="$env_value" --dry-run=client -o yaml |
  kubectl apply -f - >/dev/null
user other "$work/other.pub"
sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e '/runtimeClassName: kata/d' examples/workspace.yaml | kubectl -n "$namespace" apply -f - >/dev/null
kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$workspace" --timeout=180s >/dev/null

printf '[127.0.0.1]:%s %s\n' "$port" "$(kubectl -n "$namespace" get secret hatch-gateway-keys \
  -o jsonpath='{.data.ssh_host_ed25519_key\.pub}' | base64 -d)" >"$work/known_hosts"
kubectl -n "$namespace" port-forward svc/hatch-gateway "$port:22" >"$work/port-forward.log" 2>&1 &
forward=$!
for _ in $(seq 30); do
  grep -q Forwarding "$work/port-forward.log" && break
  sleep 1
done

ssh_config=$work/ssh_config
cat >"$ssh_config" <<CONFIG
BatchMode yes
IdentitiesOnly yes
StrictHostKeyChecking yes
UserKnownHostsFile $work/known_hosts
CONFIG
client() {
  key=$1
  shift
  ssh -F "$ssh_config" -p "$port" -i "$key" "$workspace@127.0.0.1" "$@"
}

step "prove SSH through the gateway"
expect_ok "ssh through the gateway runs a command" client "$work/client" true
if out=$(ssh -F "$ssh_config" -o UpdateHostKeys=yes -p "$port" -i "$work/client" "$workspace@127.0.0.1" true 2>&1); then
  echo "$out" | grep -q 'bad signature' && fail "a login with UpdateHostKeys warns: $out" ||
    pass "a login with UpdateHostKeys shows no host key warning"
else
  fail "a login with UpdateHostKeys failed: $out"
fi
expect_ok "a file written in the home directory" client "$work/client" 'echo kept >~/e2e-marker'
expect_ok "sftp lists the home directory" sh -c "echo ls | sftp -q -F $ssh_config -P $port -i $work/client $workspace@127.0.0.1 | grep -q e2e-marker"
expect_refused() {
  name=$1
  if out=$(client "$2" true 2>&1); then
    fail "$name: login succeeded"
  elif echo "$out" | grep -q 'Permission denied'; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}
expect_refused "an unlisted key is refused" "$work/stranger"
expect_refused "another User's key is refused" "$work/other"

prove_wake() {
  step "suspend and wake"
  kubectl -n "$namespace" patch sandbox "$workspace" --type=merge -p '{"spec":{"operatingMode":"Suspended"}}' >/dev/null
  kubectl -n "$namespace" wait --for=delete "pod/$workspace" --timeout=120s >/dev/null
  cp "$work/client.pub" "$work/query-only"
  chmod 600 "$work/query-only"
  expect_refused "a client that only knows the public key is refused" "$work/query-only"
  mode=$(kubectl -n "$namespace" get sandbox "$workspace" -o jsonpath='{.spec.operatingMode}')
  [ "$mode" = Suspended ] && pass "an unsigned key query does not wake the workspace" || fail "an unsigned key query left the workspace $mode"
  expect_ok "ssh wakes the suspended workspace and keeps its home" sh -c \
    "$(command -v ssh) -F $ssh_config -p $port -i $work/client $workspace@127.0.0.1 cat '~/e2e-marker' | grep -qx kept"
  mode=$(kubectl -n "$namespace" get sandbox "$workspace" -o jsonpath='{.spec.operatingMode}')
  [ "$mode" = Running ] && pass "the workspace is Running after the wake" || fail "the workspace is $mode after the wake"

  step "pin the workspace host key"
  host_key=/home/hatch/.local/state/hatch/ssh_host_ed25519_key
  pinned() { kubectl -n "$namespace" get sandbox "$workspace" -o jsonpath='{.metadata.annotations.hatch\.harville\.dev/host-key}'; }
  presented() { kubectl -n "$namespace" exec "$workspace" -- cut -d' ' -f1,2 "$host_key.pub"; }
  first_pin=$(pinned)
  [ -n "$first_pin" ] && [ "$first_pin" = "$(presented)" ] && pass "the first login pinned the workspace's own host key" ||
    fail "pinned host key '$first_pin' is not the workspace's '$(presented)'"
  expect_ok "a later login checks the pinned host key and succeeds" client "$work/client" true
  kubectl -n "$namespace" exec "$workspace" -- rm "$host_key" "$host_key.pub"
  kubectl -n "$namespace" patch sandbox "$workspace" --type=merge -p '{"spec":{"operatingMode":"Suspended"}}' >/dev/null
  kubectl -n "$namespace" wait --for=delete "pod/$workspace" --timeout=120s >/dev/null
  kubectl -n "$namespace" patch sandbox "$workspace" --type=merge -p '{"spec":{"operatingMode":"Running"}}' >/dev/null
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$workspace" --timeout=180s >/dev/null
  expect_refused "a workspace whose host key changed is refused" "$work/client"
  [ "$(pinned)" = "$first_pin" ] && pass "a refused host key does not replace the pin" || fail "the pin changed to '$(pinned)'"
  kubectl -n "$namespace" annotate sandbox "$workspace" hatch.harville.dev/host-key- >/dev/null
  expect_ok "deleting the annotation accepts the new host key" client "$work/client" true
  [ "$(pinned)" = "$(presented)" ] && [ "$(pinned)" != "$first_pin" ] && pass "the new host key is pinned" ||
    fail "pinned host key '$(pinned)' is not the workspace's new '$(presented)'"
}

start_neighbors
if in_group gateway; then
  prove_isolation
  prove_agents
  prove_model_endpoints
  start_scraper
  prove_wake
  prove_mcp
  prove_arch
  prove_computers
  prove_env
  prove_workspace_mcp
fi
prove_http
if in_group web; then prove_desktop; fi
if in_group gateway; then
  prove_metrics
  prove_egress
fi
if in_group web; then
  prove_web
  prove_ci
fi
if in_group lifecycle; then
  prove_build
  prove_templates
  prove_follow_default
  prove_idle
  prove_vm_runtime_policy
  prove_docker
  prove_gpu
  prove_logins
fi

[ "$failed" = 0 ]
