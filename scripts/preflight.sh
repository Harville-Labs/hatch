#!/bin/sh
set -eu

usage() {
  cat <<USAGE
usage: $0 [options]

Checks whether the cluster of the current kubectl context can run hatch, and
says how to fix each problem. Exits 1 if any check fails.

  --runtime-class NAME   the VM RuntimeClass, isolation.runtimeClassName (default kata)
  --allow-runc           skip the RuntimeClass checks, for a test cluster installed with isolation.allowRunc=true
  --storage-class NAME   the StorageClass to check (default the cluster's default)
  --namespace NAME       the namespace hatch will be installed in (default hatch)
  --image IMAGE          the probe pods' image; it needs busybox's sh, httpd and wget
  --no-probes            create nothing; the checks that need a pod are reported as skipped
  --json                 print one JSON object instead of text
USAGE
}

runtime_class=kata
storage_class=
namespace=hatch
image=gcr.io/go-containerregistry/crane/debug:v0.22.1@sha256:e78770b31258a3846f878036d9c1f63fbe4c871f9f56990bf77fd95c013e3c1b
allow_runc=
probes=1
json=
while [ $# -gt 0 ]; do
  case $1 in
  (--runtime-class | --storage-class | --namespace | --image)
    if [ -z "${2:-}" ]; then
      echo "error: $1 needs a value" >&2
      exit 2
    fi
    case $1 in
    (--runtime-class) runtime_class=$2 ;;
    (--storage-class) storage_class=$2 ;;
    (--namespace) namespace=$2 ;;
    (--image) image=$2 ;;
    esac
    shift
    ;;
  (--allow-runc) allow_runc=1 ;;
  (--no-probes) probes= ;;
  (--json) json=1 ;;
  (-h | --help) usage && exit 0 ;;
  (*) usage >&2 && exit 2 ;;
  esac
  shift
done
for tool in kubectl jq; do
  if ! command -v "$tool" >/dev/null; then
    echo "error: $tool is not installed" >&2
    exit 2
  fi
done

agent_sandbox=v1.0.14
agent_sandbox_url=https://github.com/kubernetes-sigs/agent-sandbox/releases/download/$agent_sandbox
agent_sandbox_fix="kubectl apply --server-side -f $agent_sandbox_url/sandbox.yaml -f $agent_sandbox_url/extensions.yaml"
probe_namespace=
pids=
work=$(mktemp -d)
: >"$work/results"

kube() { kubectl --request-timeout=20s "$@"; }
probe_kube() { kube -n "$probe_namespace" "$@"; }

stop_retaining_volumes() {
  for volume in $(kube get persistentvolumes -o json 2>/dev/null | jq -r --arg namespace "$probe_namespace" \
    '.items[] | select(.spec.claimRef.namespace == $namespace and .spec.persistentVolumeReclaimPolicy == "Retain") | .metadata.name'); do
    kube patch persistentvolume "$volume" -p '{"spec":{"persistentVolumeReclaimPolicy":"Delete"}}' >/dev/null || true
  done
}

cleanup() {
  trap '' HUP INT PIPE TERM
  for pid in $pids; do
    kill "$pid" 2>/dev/null || true
  done
  if [ -n "$probe_namespace" ]; then
    echo "deleting namespace $probe_namespace" >&2 || true
    stop_retaining_volumes
    kubectl delete namespace "$probe_namespace" --ignore-not-found --timeout=60s >/dev/null ||
      echo "error: namespace $probe_namespace may remain. Run: kubectl delete namespace $probe_namespace" >&2 || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 141' PIPE
trap 'exit 143' TERM

report() {
  jq -nc --arg check "$1" --arg status "$2" --arg message "$3" --arg fix "${4:-}" '
    {$check, $status, message: ($message | gsub("\\s+"; " ") | .[:600])} + if $fix == "" then {} else {$fix} end'
}

show() {
  cat "$1" >>"$work/results"
  [ -n "$json" ] || jq -r '
    ({ok: "ok  ", warn: "warn", fail: "FAIL", skipped: "skip", info: "info"}[.status]) + " " + .message +
    if .fix then "\n     fix: " + .fix else "" end' "$1"
}

run() {
  "$@" >"$work/check"
  show "$work/check"
}

finish() {
  result=$(jq -rs 'map(.status) | if index("fail") then "fail" elif index("skipped") then "incomplete" else "pass" end' "$work/results")
  if [ -n "$json" ]; then
    jq -s --arg result "$result" '{$result, checks: .}' "$work/results"
  else
    case $result in
    (pass) echo "This cluster can run hatch." ;;
    (incomplete) echo "No check failed, but the skipped ones prove nothing. Run again without --no-probes." ;;
    (fail) echo "This cluster can't run hatch yet. Fix each FAIL above, then run this again." ;;
    esac
  fi
  [ "$result" != fail ] || exit 1
  exit 0
}

check_version() {
  if ! version=$(kube version -o json 2>"$work/error"); then
    report kubernetes fail "can't reach the cluster: $(cat "$work/error")" "Point kubectl at the cluster: kubectl config use-context <context>"
    return
  fi
  name=$(printf '%s\n' "$version" | jq -r .serverVersion.gitVersion)
  minor=$(printf '%s\n' "$version" | jq '.serverVersion | (.major | tonumber) * 1000 + (.minor | gsub("[^0-9].*"; "") | tonumber)')
  if [ "$minor" -lt 1030 ]; then
    report kubernetes fail "Kubernetes $name is older than 1.30" "Upgrade the cluster to Kubernetes 1.33 or later"
  elif [ "$minor" -lt 1033 ]; then
    report kubernetes warn "Kubernetes $name can't resize a running workspace in place, so every size change restarts it" \
      "Upgrade the cluster to Kubernetes 1.33 or later"
  else
    report kubernetes ok "Kubernetes $name"
  fi
}

serves() { kube get --raw "/apis/$1" 2>/dev/null | jq -e --arg name "$2" 'any(.resources[]; .name == $name)' >/dev/null; }

check_admission() {
  if serves admissionregistration.k8s.io/v1 validatingadmissionpolicies; then
    report admission-policy ok "ValidatingAdmissionPolicy v1 is served"
  else
    report admission-policy fail "ValidatingAdmissionPolicy admissionregistration.k8s.io/v1 is not served, so nothing would hold workspace pods to hatch's rules" \
      "Upgrade to Kubernetes 1.30 or later, and don't turn the API off in the API server's --runtime-config"
  fi
}

check_agent_sandbox() {
  missing=
  for crd in agents.x-k8s.io/v1beta1/sandboxes extensions.agents.x-k8s.io/v1beta1/sandboxclaims \
    extensions.agents.x-k8s.io/v1beta1/sandboxtemplates extensions.agents.x-k8s.io/v1beta1/sandboxwarmpools; do
    serves "${crd%/*}" "${crd##*/}" || missing="$missing ${crd##*/}.${crd%/*}"
  done
  if [ -n "$missing" ]; then
    report agent-sandbox-crds fail "agent-sandbox APIs are not served:$missing" "$agent_sandbox_fix"
  else
    report agent-sandbox-crds ok "agent-sandbox serves Sandbox, SandboxClaim, SandboxTemplate and SandboxWarmPool at v1beta1"
  fi

  if ! deployments=$(kube get deployments -A -o json 2>"$work/error"); then
    report agent-sandbox-controller fail "can't list Deployments to find the agent-sandbox controller: $(cat "$work/error")" \
      "Run this as a cluster admin"
    return
  fi
  controller=$(printf '%s\n' "$deployments" | jq -r --arg wanted "$agent_sandbox" '
    def release: ltrimstr("v") | split(".") | map(tonumber);
    [.items[] | . as $d | .spec.template.spec.containers[] | select(.image | test("/agent-sandbox-controller[:@]")) |
      {name: "\($d.metadata.namespace)/\($d.metadata.name)", available: (($d.status.availableReplicas // 0) > 0),
       tag: ((.image | capture(":(?<tag>v[0-9]+\\.[0-9]+\\.[0-9]+)(@|$)") | .tag) // "")}] |
    (map(select(.available)) + .)[0] // empty |
    "\(.available) \(.tag != "" and (.tag | release) < ($wanted | release)) \(.name) \(.tag)"')
  case $controller in
  ("")
    report agent-sandbox-controller fail "no Deployment runs the agent-sandbox-controller image, so no workspace would start" "$agent_sandbox_fix"
    ;;
  (false*)
    report agent-sandbox-controller fail "the agent-sandbox controller has no available replica: ${controller#* * }" \
      "Find out why its pods don't run: kubectl -n $(echo "${controller#* * }" | cut -d/ -f1) describe pods"
    ;;
  (*" true "*)
    report agent-sandbox-controller fail "the agent-sandbox controller is older than $agent_sandbox: ${controller#* * }" "$agent_sandbox_fix"
    ;;
  (*)
    report agent-sandbox-controller ok "the agent-sandbox controller is available: ${controller#* * }"
    ;;
  esac
}

runtime_found=
check_runtime_class() {
  if [ -n "$allow_runc" ]; then
    report runtime-class warn "RuntimeClass not checked (--allow-runc): workspaces would share the node's kernel" \
      "Use a VM runtime such as Kata for anything but a test cluster"
  elif handler=$(kube get runtimeclass "$runtime_class" -o jsonpath='{.handler}' 2>"$work/error"); then
    runtime_found=1
    report runtime-class ok "RuntimeClass $runtime_class exists, with handler $handler"
  else
    report runtime-class fail "can't read RuntimeClass $runtime_class: $(cat "$work/error")" \
      "Install Kata Containers on the nodes with kata-deploy, or pass --runtime-class with the name of a VM RuntimeClass from: kubectl get runtimeclass"
  fi
}

storage_found=
check_storage_class() {
  if ! classes=$(kube get storageclass -o json 2>"$work/error"); then
    report storage-class fail "can't list StorageClasses: $(cat "$work/error")" "Run this as a cluster admin"
    return
  fi
  class=$(printf '%s\n' "$classes" | jq -c --arg name "$storage_class" '
    def default: .metadata.annotations // {} |
      .["storageclass.kubernetes.io/is-default-class"] == "true" or .["storageclass.beta.kubernetes.io/is-default-class"] == "true";
    [.items[] | select(if $name == "" then default else .metadata.name == $name end)] | sort_by(.metadata.creationTimestamp) | last // empty')
  if [ -z "$class" ]; then
    if [ -n "$storage_class" ]; then
      report storage-class fail "no StorageClass $storage_class" "Pass --storage-class with a name from: kubectl get storageclass"
    else
      report storage-class fail "no default StorageClass, so a workspace's disk would stay Pending" \
        "kubectl annotate storageclass <name> storageclass.kubernetes.io/is-default-class=true"
    fi
    return
  fi
  storage_found=1
  storage_class=$(printf '%s\n' "$class" | jq -r .metadata.name)
  provisioner=$(printf '%s\n' "$class" | jq -r .provisioner)
  report storage-class ok "StorageClass $storage_class exists, with provisioner $provisioner"
  snapshots=$(kube get volumesnapshotclasses.snapshot.storage.k8s.io -o json 2>/dev/null |
    jq -r --arg driver "$provisioner" '[.items[] | select(.driver == $driver) | .metadata.name] | join(", ")') || snapshots=
  if [ -n "$snapshots" ]; then
    report volume-snapshots info "VolumeSnapshotClass for $provisioner: $snapshots"
  else
    report volume-snapshots info "no VolumeSnapshotClass for $provisioner; only checkpoints need one"
  fi
}

check_permissions() {
  reviews=$(jq -n --arg namespace "$namespace" '
    def review($namespace): split("/") | {
      apiVersion: "authorization.k8s.io/v1", kind: "SelfSubjectAccessReview",
      spec: {resourceAttributes: {verb: "create", group: .[0], resource: .[1], $namespace}}};
    {apiVersion: "v1", kind: "List", items: (
      (["/secrets", "/serviceaccounts", "/configmaps", "/services", "apps/deployments", "networking.k8s.io/networkpolicies",
        "rbac.authorization.k8s.io/roles", "rbac.authorization.k8s.io/rolebindings"] | map(review($namespace))) +
      (["/namespaces", "apiextensions.k8s.io/customresourcedefinitions", "rbac.authorization.k8s.io/clusterroles",
        "rbac.authorization.k8s.io/clusterrolebindings", "admissionregistration.k8s.io/validatingadmissionpolicies",
        "admissionregistration.k8s.io/validatingadmissionpolicybindings"] | map(review(""))))}')
  if ! answers=$(printf '%s\n' "$reviews" | kube create -f - -o json 2>"$work/error"); then
    report permissions fail "can't ask what you may create: $(cat "$work/error")" "Run this as a cluster admin"
    return
  fi
  denied=$(printf '%s\n' "$answers" | jq -rs '
    [.[] | (.items // [.])[] | select(.status.allowed | not) | .spec.resourceAttributes.resource] | join(", ")')
  if [ -n "$denied" ]; then
    report permissions fail "you may not create what the chart creates in namespace $namespace and cluster-wide: $denied" \
      "Install as a cluster admin, or have one grant you these"
  else
    report permissions ok "you may create everything the chart creates by default"
  fi
}

pod() {
  jq -n --arg name "$1" --arg command "$2" --arg runtime "${3:-}" --arg claim "${4:-}" --arg image "$image" '{
    apiVersion: "v1", kind: "Pod",
    metadata: {$name, labels: {"app.kubernetes.io/name": "hatch-preflight", probe: $name}},
    spec: ({
      restartPolicy: "Never", automountServiceAccountToken: false, enableServiceLinks: false, terminationGracePeriodSeconds: 1,
      securityContext: {runAsNonRoot: true, runAsUser: 1000, runAsGroup: 1000, fsGroup: 1000, seccompProfile: {type: "RuntimeDefault"}},
      containers: [{
        name: "probe", $image, command: ["sh", "-c", $command],
        resources: {requests: {cpu: "10m", memory: "32Mi"}, limits: {cpu: "500m", memory: "128Mi"}},
        securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: ["ALL"]}}
      } + if $claim == "" then {} else {volumeMounts: [{name: "data", mountPath: "/data"}]} end]
    } + if $claim == "" then {} else {volumes: [{name: "data", persistentVolumeClaim: {claimName: $claim}}]} end
      + if $runtime == "" then {} else {runtimeClassName: $runtime} end)}' |
    probe_kube create -f - >/dev/null
}

why() {
  waiting=$(probe_kube get pod "$1" -o json | jq -r '.status.containerStatuses[0].state |
    (.waiting // .terminated // empty) | select(.reason != "ContainerCreating") | "\(.reason): \(.message // "exit code \(.exitCode)")"')
  [ -n "$waiting" ] || waiting=$(probe_kube get events -o json | jq -r --arg name "$1" '
    [.items[] | select(.type == "Warning" and .involvedObject.name == $name)] | sort_by(.lastTimestamp // .eventTime) | last.message // "it is still pending"')
  echo "$waiting"
}

wait_pod() { kubectl -n "$probe_namespace" wait "pod/$1" --for="$2" --timeout=90s >/dev/null 2>&1; }

pull_fix="If the nodes can't pull $image, pass --image with a copy they can"

probe_runtime() {
  pod runtime 'uname -r' "$runtime_class"
  if ! wait_pod runtime jsonpath='{.status.phase}'=Succeeded; then
    report runtime-boot fail "a pod under RuntimeClass $runtime_class didn't run: $(why runtime)" \
      "Install the runtime on every node that runs workspaces, and check its handler in the node's container runtime config. $pull_fix"
    return
  fi
  kernel=$(probe_kube logs runtime)
  node=$(probe_kube get pod runtime -o jsonpath='{.spec.nodeName}')
  node_kernel=$(kube get node "$node" -o jsonpath='{.status.nodeInfo.kernelVersion}')
  if [ -z "$kernel" ] || [ "$kernel" = "$node_kernel" ]; then
    report runtime-boot fail "a pod under RuntimeClass $runtime_class runs on node $node's own kernel, ${node_kernel:-unknown}" \
      "Pass --runtime-class with a RuntimeClass whose handler starts a VM, such as Kata's"
  else
    report runtime-boot ok "a pod under RuntimeClass $runtime_class on node $node has its own kernel, $kernel (the node's is $node_kernel)"
  fi
}

last_seen() { probe_kube logs "$1" --tail=2 2>/dev/null | sort -u | tr '\n' ' '; }

probe_network() {
  pod server 'echo hatch >/tmp/index.html && exec httpd -f -p 8080 -h /tmp'
  if ! wait_pod server condition=Ready; then
    report network-policy fail "the network probe's server didn't start: $(why server)" "$pull_fix"
    return
  fi
  address=$(probe_kube get pod server -o jsonpath='{.status.podIP}')
  case $address in (*:*) address="[$address]" ;; esac
  for name in egress ingress; do
    pod "$name" "while :; do if wget -q -T 2 -O /dev/null 'http://$address:8080/' 2>/dev/null; then echo reached; else echo blocked; fi; sleep 1; done"
  done
  for name in egress ingress; do
    if ! wait_pod "$name" condition=Ready; then
      report network-policy fail "the network probe's client didn't start: $(why "$name")" "$pull_fix"
      return
    fi
  done
  poll reached 30
  if [ -n "$others" ]; then
    report network-policy fail "one pod can't reach another even without a NetworkPolicy" \
      "Fix the cluster's network plugin, or remove the policy that denies traffic in new namespaces"
    return
  fi
  jq -n '{apiVersion: "v1", kind: "List", items: [
    {apiVersion: "networking.k8s.io/v1", kind: "NetworkPolicy", metadata: {name: "egress"},
     spec: {podSelector: {matchLabels: {probe: "egress"}}, policyTypes: ["Egress"]}},
    {apiVersion: "networking.k8s.io/v1", kind: "NetworkPolicy", metadata: {name: "ingress"},
     spec: {podSelector: {matchLabels: {probe: "server"}}, policyTypes: ["Ingress"],
       ingress: [{from: [{podSelector: {matchLabels: {probe: "egress"}}}]}]}}]}' | probe_kube create -f - >/dev/null
  poll blocked 30
  if [ -n "$others" ]; then
    report network-policy fail "NetworkPolicy is not enforced for:$others. Workspaces could reach each other, the nodes and the Kubernetes API" \
      "Use a network plugin that enforces NetworkPolicy, such as Calico or Cilium"
  elif [ "$(probe_kube get pod server -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')" != True ]; then
    report network-policy fail "the network probe's server stopped, so the probe proves nothing: $(why server)" "Run this again"
  else
    report network-policy ok "NetworkPolicy is enforced: a deny policy cut off a pod that had access, for egress and for ingress"
  fi
}

poll() {
  for _ in $(seq "$2"); do
    others=
    for name in egress ingress; do
      [ "$(last_seen "$name")" = "$1 " ] || others="$others $name"
    done
    [ -n "$others" ] || return 0
    sleep 1
  done
}

probe_storage() {
  jq -n --arg class "$storage_class" '{apiVersion: "v1", kind: "PersistentVolumeClaim", metadata: {name: "storage"},
    spec: {accessModes: ["ReadWriteOnce"], storageClassName: $class, resources: {requests: {storage: "1Gi"}}}}' |
    probe_kube create -f - >/dev/null
  pod storage 'if echo hatch >/data/probe; then echo writable; else ls -ldn /data; fi 2>&1' '' storage
  if ! wait_pod storage jsonpath='{.status.phase}'=Succeeded; then
    report storage fail "a pod with a volume from StorageClass $storage_class didn't run: $(why storage)" \
      "Check the provisioner's pods and logs. $pull_fix"
    return
  fi
  wrote=$(probe_kube logs storage)
  if [ "$wrote" = writable ]; then
    report storage ok "StorageClass $storage_class binds a volume that uid 1000 can write with fsGroup 1000"
  else
    report storage fail "uid 1000 can't write to a volume from StorageClass $storage_class with fsGroup 1000: $wrote" \
      "Use a StorageClass whose driver supports fsGroup, or whose volumes are writable by any user"
  fi
}

create_probe_namespace() {
  probe_namespace=hatch-preflight-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
  echo "running probes in temporary namespace $probe_namespace; this takes about a minute" >&2
  jq -n --arg name "$probe_namespace" '{apiVersion: "v1", kind: "Namespace", metadata: {$name, labels: {
    "app.kubernetes.io/name": "hatch-preflight", "pod-security.kubernetes.io/enforce": "restricted"}}}' |
    kube create -f - 2>"$work/error" >/dev/null || {
      ! grep -q Forbidden "$work/error" || probe_namespace=
      return 1
    }
  for _ in $(seq 20); do
    ! probe_kube get serviceaccount default >/dev/null 2>&1 || return 0
    sleep 1
  done
  echo "its default ServiceAccount never appeared" >"$work/error"
  return 1
}

skip() { report "$1" skipped "$2"; }

plan() {
  check=$1 probe=$2 found=$3 what=$4
  if [ -z "$found" ]; then
    skip "$check" "$what: not probed, because the class check failed" >"$work/$check.out"
  elif [ -z "$probes" ]; then
    skip "$check" "$what: not probed (--no-probes)" >"$work/$check.out"
  elif [ -n "$namespace_error" ]; then
    skip "$check" "$what: not probed, because the probe namespace couldn't be created" >"$work/$check.out"
  else
    ("$probe") >"$work/$check.out" 2>"$work/$check.err" &
    pids="$pids $!"
  fi
  planned="$planned $check"
}

[ -n "$json" ] || echo "checking the cluster of kubectl context $(kubectl config current-context 2>/dev/null || echo '(none)')"
run check_version
jq -e 'select(.status == "fail" and (.message | startswith("can'\''t reach")))' "$work/results" >/dev/null && finish
run check_admission
run check_agent_sandbox
run check_runtime_class
run check_storage_class
run check_permissions

namespace_error=
if [ -n "$probes" ] && ! create_probe_namespace; then
  namespace_error=1
  run report probe-namespace fail "can't create a namespace for the probes: $(cat "$work/error")" "Run this as a cluster admin, or pass --no-probes"
fi
planned=
[ -n "$allow_runc" ] || plan runtime-boot probe_runtime "$runtime_found" "the VM runtime boots a pod"
plan network-policy probe_network 1 "NetworkPolicy is enforced"
plan storage probe_storage "$storage_found" "a volume binds and is writable"
for pid in $pids; do
  wait "$pid" || true
done
pids=
for check in $planned; do
  [ -s "$work/$check.out" ] || report "$check" fail "the $check probe stopped: $(cat "$work/$check.err")" "Run this again as a cluster admin" >"$work/$check.out"
  show "$work/$check.out"
done
finish
