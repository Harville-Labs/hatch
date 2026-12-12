# shellcheck shell=sh
# Sourced by run.sh after isolation.sh. Proves the Docker workspace in examples/workspace-docker.yaml:
# admission refuses its privileged daemon without the VM runtime, and with it the workspace builds and
# runs containers on a daemon of its own, not the node's container runtime.
#
# kind can't run Kata. The "VM runtime" here is RuntimeClass e2e-vm with handler runc, a stand-in that
# lets the privileged sidecar start so the rest can be tested. It isolates nothing; never use it outside
# this test. The daemon image comes from Docker Hub's mirror.gcr.io copy, by the same digest, to stay
# clear of Docker Hub's pull limits.

docker_sandbox() {
  sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e 's#image: docker:#image: mirror.gcr.io/library/docker:#' -e "s/^  name: dev-docker\$/  name: $1/" \
    -e "s/runtimeClassName: kata/runtimeClassName: $2/" -e '/runtimeClassName: $/d' examples/workspace-docker.yaml
}

# Waits until the live policy admits a pod only the new setting admits: a privileged pod under runtime
# class $1, or a workspace pod with no runtime class when $1 is empty.
set_runtime_class() {
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set "isolation.runtimeClassName=$1" \
    --wait --timeout 120s >/dev/null
  for _ in $(seq 30); do
    if [ -n "$1" ]; then
      test_pod 'hatch.harville.dev/workspace: "true"' "automountServiceAccountToken: false, runtimeClassName: $1" 'privileged: true'
    else
      test_pod 'hatch.harville.dev/workspace: "true"' 'automountServiceAccountToken: false' ''
    fi | kubectl -n "$namespace" create --dry-run=server -f - >/dev/null 2>&1 && return
    sleep 1
  done
}

docker_client() {
  # shellcheck disable=SC2086
  ssh $ssh_opts -p "$port" -i "$work/client" "$1@127.0.0.1" "$2"
}

prove_docker() {
  step "prove a Docker workspace is refused without the VM runtime"
  set_runtime_class ''
  docker_sandbox dev-docker-runc '' | kubectl -n "$namespace" apply -f - >/dev/null
  refusal=
  for _ in $(seq 60); do
    refusal=$(kubectl -n "$namespace" get events --field-selector involvedObject.name=dev-docker-runc \
      -o jsonpath='{.items[*].message}' | grep -o 'Privileged containers are refused[^.]*' || true)
    [ -n "$refusal" ] && break
    sleep 1
  done
  if [ -n "$refusal" ] && ! kubectl -n "$namespace" get pod dev-docker-runc >/dev/null 2>&1; then
    pass "admission refuses the Docker workspace's pod under runc"
  else
    fail "admission refuses the Docker workspace's pod under runc: $(kubectl -n "$namespace" get events \
      --field-selector involvedObject.name=dev-docker-runc -o jsonpath='{.items[*].message}')"
  fi
  kubectl -n "$namespace" delete sandbox dev-docker-runc --wait >/dev/null

  step "prove a Docker workspace builds and runs containers on its own daemon (e2e-vm is runc: a test stand-in)"
  kubectl apply -f - >/dev/null <<RC
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata: {name: e2e-vm}
handler: runc
RC
  set_runtime_class e2e-vm
  docker_sandbox dev-docker e2e-vm | kubectl -n "$namespace" apply -f - >/dev/null
  if ! kubectl -n "$namespace" wait --for=condition=Ready sandbox/dev-docker --timeout=240s >/dev/null; then
    fail "the Docker workspace becomes ready"
    kubectl -n "$namespace" logs dev-docker -c docker --tail=50 >&2 || true
    return
  fi
  expect_ok "ssh into the Docker workspace runs a container" docker_client dev-docker \
    'docker run --rm mirror.gcr.io/library/hello-world | grep -q "Hello from Docker"'
  expect_ok "the Docker workspace builds an image" docker_client dev-docker \
    'printf "FROM mirror.gcr.io/library/hello-world\n" | docker build -q -t e2e-build - && docker image inspect e2e-build >/dev/null'
  daemon=$(docker_client dev-docker "docker info --format '{{.Name}}'" 2>&1 || true)
  [ "$daemon" = dev-docker ] && pass "the workspace's daemon runs in its own pod" ||
    fail "the workspace's daemon runs in its own pod: docker info names $daemon"
  containers=$(docker_client dev-docker "docker ps -a --format '{{.Names}}'" 2>&1 || true)
  [ -z "$containers" ] && pass "the workspace's daemon sees none of the node's containers" ||
    fail "the workspace's daemon sees none of the node's containers: it lists $containers"
  node=$(kubectl -n "$namespace" get pod dev-docker -o jsonpath='{.spec.nodeName}')
  if docker exec "$node" crictl images | grep -q hello-world; then
    fail "the node's container runtime never pulled the workspace's image"
  else
    pass "the node's container runtime never pulled the workspace's image"
  fi
}
