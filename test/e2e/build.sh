# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Runs a plain registry beside the kind cluster as the chart's build repository, on a Docker
# network outside isolation.deniedCIDRs so build pods may reach it, and drives build_image through the MCP server:
# a build that adds a package, a workspace restarted on it with its home intact, and the refusals.

registry_name=$cluster-registry
registry_subnet=${HATCH_E2E_REGISTRY_SUBNET:-100.64.250}
registry=$registry_subnet.2:5000

start_registry() {
  step "start a registry for builds at $registry"
  stop_registry
  docker network create --subnet "$registry_subnet.0/24" "$registry_name" >/dev/null
  docker run -d --name "$registry_name" --network "$registry_name" --ip "$registry_subnet.2" \
    mirror.gcr.io/library/registry:2@sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373 >/dev/null
  for node in $("$kind" get nodes --name "$cluster"); do
    docker network connect "$registry_name" "$node"
    docker exec "$node" mkdir -p "/etc/containerd/certs.d/$registry"
    printf '[host."http://%s"]\n  capabilities = ["pull", "resolve"]\n' "$registry" |
      docker exec -i "$node" tee "/etc/containerd/certs.d/$registry/hosts.toml" >/dev/null
  done
  for _ in $(seq 30); do
    docker exec "$registry_name" wget -q -O /dev/null "http://localhost:5000/v2/" 2>/dev/null && break
    sleep 1
  done
  docker save "$workspace_image" | docker run --rm -i --network "$registry_name" --entrypoint sh \
    gcr.io/go-containerregistry/crane/debug:v0.22.1@sha256:e78770b31258a3846f878036d9c1f63fbe4c871f9f56990bf77fd95c013e3c1b \
    -c "cat >/tmp/base.tar && crane push --insecure /tmp/base.tar $registry/hatch/workspace:$tag" >/dev/null
}

stop_registry() {
  docker rm -f "$registry_name" >/dev/null 2>&1 || true
  docker network rm "$registry_name" >/dev/null 2>&1 || true
}

# Calls build_image with Dockerfile $2 as the User of key $1 and follows it with build_status until it ends.
build() {
  build_out=$(mcp "$1" build_image "$(jq -nc --arg d "$2" '{dockerfile: $d}')") || return 1
  build_name=$(printf "%s\n" "$build_out" | jq -r .build)
  for _ in $(seq 12); do
    [ "$(printf "%s\n" "$build_out" | jq -r .state)" = running ] || break
    build_out=$(mcp "$1" build_status "{\"build\":\"$build_name\"}") || return 1
  done
  printf "%s\n" "$build_out"
}

prove_build() {
  start_registry
  step "prove build_image"
  kubectl -n "$namespace" create secret docker-registry hatch-e2e-push --docker-server="$registry" \
    --docker-username=e2e --docker-password=e2e --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set images.buildRepository="$registry/hatch-workspaces" --set images.pushSecret=hatch-e2e-push \
    --set images.buildBase="$registry/hatch/workspace" --set builds.insecureRegistry=true >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  for _ in $(seq 30); do
    mcp "$work/client" list_workspaces >/dev/null 2>&1 && break
    sleep 1
  done

  ws=builder
  expect_mcp "create a workspace to rebuild" "\"name\":\"$ws\"" "$work/client" create_workspace \
    "{\"name\":\"$ws\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  expect_ok "a file written in the workspace's home" ssh_as "$work/client" "$ws" 'echo built >~/build-marker'

  dockerfile=$(cat <<DOCKERFILE
FROM $registry/hatch/workspace:$tag
USER root
RUN apt-get update && apt-get install -y --no-install-recommends jq && rm -rf /var/lib/apt/lists/*
RUN for target in $api_ip:443 $node_ip:6443; do \
      if timeout 5 bash -c "</dev/tcp/\${target%:*}/\${target#*:}"; then echo "build reached \$target"; exit 1; fi; \
    done; echo "the build pod can't reach the Kubernetes API"
USER 1000:1000
DOCKERFILE
)
  if ! out=$(build "$work/client" "$dockerfile" 2>&1); then
    fail "build_image builds an image: $out"
    return
  fi
  image=$(printf "%s\n" "$out" | jq -r '.image // empty')
  case $image in
    "$registry/hatch-workspaces/ada@sha256:"*) pass "build_image pushes the image to the caller's path and reports it pinned by digest" ;;
    *) fail "build_image builds an image: $out" ;;
  esac
  printf "%s\n" "$out" | jq -r .log | grep -q "can't reach the Kubernetes API" &&
    pass "the build pod can't reach the Kubernetes API" || fail "the build pod can't reach the Kubernetes API: $out"
  [ -n "$image" ] || return

  expect_mcp "update_workspace moves the workspace to the built image" '"state"' "$work/client" update_workspace \
    "{\"name\":\"$ws\",\"image\":\"$image\"}"
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$ws" --timeout=180s >/dev/null
  expect_ok "the built image has the package" ssh_as "$work/client" "$ws" 'jq --version'
  expect_ok "the rebuilt workspace kept its home" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $ws@127.0.0.1 cat '~/build-marker' | grep -qx built"

  expect_mcp_refused "build_image refuses a Dockerfile not FROM the base" 'must start FROM the hatch workspace base image' \
    "$work/client" build_image '{"dockerfile":"FROM docker.io/library/alpine:3\nRUN apk add jq"}'
  expect_mcp_refused "update_workspace refuses an image outside buildRepository and images.allowed" 'images.allowed' \
    "$work/client" update_workspace "{\"name\":\"$ws\",\"image\":\"$registry/hatch/workspace:$tag\"}"
  expect_mcp_refused "update_workspace refuses the caller's own build by tag" 'images.allowed' \
    "$work/client" update_workspace "{\"name\":\"$ws\",\"image\":\"$registry/hatch-workspaces/ada:latest\"}"
  expect_mcp_refused "another User can't run the caller's build" 'images.allowed' \
    "$work/other" create_workspace "{\"name\":\"stolen\",\"image\":\"$image\",\"disk\":\"1Gi\"}"

  step "prove admission confines Unconfined profiles to the build container"
  build_labels='hatch.harville.dev/workspace: "true", hatch.harville.dev/build: "true"'
  unconfined='seccompProfile: {type: Unconfined}'
  test_pod 'hatch.harville.dev/workspace: "true"' 'automountServiceAccountToken: false' "$unconfined" |
    expect_admission_refuses "a workspace pod with Unconfined seccomp" hatch-workspace-pods
  test_pod "$build_labels" 'automountServiceAccountToken: false' "$unconfined" |
    expect_admission_refuses "a build pod with Unconfined seccomp outside its buildkit init container" hatch-workspace-pods
  build_pod "$build_labels" "$unconfined" | expect_admission_admits "a build pod's buildkit init container with Unconfined seccomp"
  build_pod 'hatch.harville.dev/workspace: "true"' "$unconfined" |
    expect_admission_refuses "an Unconfined buildkit init container outside a build pod" hatch-workspace-pods

  expect_mcp "delete the rebuilt workspace" "\"deleted\":\"$ws\"" "$work/client" delete_workspace "{\"name\":\"$ws\",\"confirm\":\"$ws\"}"
}

build_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: admission-probe, labels: {$1}}
spec:
  automountServiceAccountToken: false
  initContainers: [{name: buildkit, image: $workspace_image, securityContext: {$2}}]
  containers: [{name: c, image: $workspace_image}]
POD
}
