# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after isolation.sh. Proves the Docker workspace in examples/workspace-docker.yaml:
# admission refuses its privileged daemon without the VM runtime, and with it the workspace builds and
# runs containers on a daemon of its own, not the node's container runtime.
#
# kind can't run Kata. The "VM runtime" here is RuntimeClass e2e-vm with handler runc, a stand-in that
# lets the privileged sidecar start so the rest can be tested. It isolates nothing; never use it outside
# this test. The daemon image is the one run.sh builds and loads.

# kind's local-path StorageClass can't provision the block volume a Docker workspace's daemon needs, so
# attach_docker_disk binds the claim of workspace $1 to a loop device on the node instead.
docker_disk=
docker_disk_node=

attach_docker_disk() {
  docker_disk_node=$(kubectl get nodes -o name | head -n 1 | cut -d/ -f2)
  docker_disk=$(docker exec "$docker_disk_node" sh -c "truncate -s 20G /var/$1-docker.img && d=\$(losetup -f) && { [ -b \$d ] || mknod \$d b 7 \${d#/dev/loop}; } && losetup \$d /var/$1-docker.img && echo \$d")
  kubectl apply -f - >/dev/null <<PV
apiVersion: v1
kind: PersistentVolume
metadata: {name: e2e-docker-$1}
spec:
  capacity: {storage: 20Gi}
  volumeMode: Block
  accessModes: [ReadWriteOnce]
  storageClassName: standard
  claimRef: {namespace: $namespace, name: docker-$1}
  local: {path: $docker_disk}
  nodeAffinity:
    required:
      nodeSelectorTerms:
        - matchExpressions: [{key: kubernetes.io/hostname, operator: In, values: [$docker_disk_node]}]
PV
}

detach_docker_disk() {
  if [ -n "$docker_disk" ]; then docker exec "$docker_disk_node" losetup -d "$docker_disk" 2>/dev/null || true; fi
}

docker_sandbox() {
  sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e "s#ghcr.io/harville-labs/hatch/docker:latest#$docker_image#" -e "s/^  name: dev-docker\$/  name: $1/" \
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
  # shellcheck disable=SC2086 # $ssh_opts is a word list of ssh options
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
  attach_docker_disk dev-docker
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
  # shellcheck disable=SC2016 # an awk program
  source=$(kubectl -n "$namespace" exec dev-docker -c docker -- awk '$2 == "/var/lib/docker" { print $1 }' /proc/mounts | tail -1)
  [ "$source" = /dev/hatch-docker ] && pass "the daemon keeps its images on the workspace's block volume" ||
    fail "the daemon keeps its images on the workspace's block volume: /var/lib/docker is mounted from '$source'"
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
