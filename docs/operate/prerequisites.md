# Prerequisites

hatch runs on an existing Kubernetes cluster. Check these before you [install](install.md).

## Check the cluster

From a clone of [the hatch repository](https://github.com/Harville-Labs/hatch), with `kubectl` pointed at the cluster as a cluster admin and `jq` installed, run:

```sh
scripts/preflight.sh
```

It prints `ok`, `warn` or `FAIL` for each check, with a fix under each problem, and exits 1 if any check fails:

| Check | Passes when |
|---|---|
| Kubernetes | The version is 1.30 or later. Before 1.33 it warns, because size changes restart the workspace. |
| Admission | `ValidatingAdmissionPolicy` v1 is served. |
| agent-sandbox | Its four APIs are served at `v1beta1`, and its controller is available at v1.0.14 or later. |
| VM runtime | The RuntimeClass exists, and a pod under it runs a different kernel from its node's. |
| NetworkPolicy | A deny policy cuts off a pod that could reach another, for egress and for ingress. |
| Storage | The default StorageClass binds a volume that uid 1000 can write with `fsGroup` 1000. It also reports, without judging, whether a `VolumeSnapshotClass` exists for the provisioner. |
| Permissions | You may create every kind of object the chart creates by default. |

The VM runtime, NetworkPolicy and storage checks start small pods in a temporary namespace, `hatch-preflight-<random>`, which the script deletes when it ends, fails or is interrupted. The rest only read.

| Option | Effect |
|---|---|
| `--runtime-class <name>` | Checks this RuntimeClass, for an install that changes `isolation.runtimeClassName`. |
| `--allow-runc` | Skips the RuntimeClass, for a [test cluster without a VM runtime](isolation.md#testing-without-a-vm-runtime). |
| `--storage-class <name>` | Checks this StorageClass instead of the default. |
| `--namespace <name>` | Checks your permissions in this namespace instead of `hatch`. |
| `--image <image>` | Runs the probe pods from this image, for a cluster that can't pull from `gcr.io`. It needs busybox's `sh`, `httpd` and `wget`. |
| `--no-probes` | Creates nothing. The checks that need a pod are reported as `skip`, which proves nothing about them. |
| `--json` | Prints one object for an agent: `result` (`pass`, `incomplete` when a check was skipped, or `fail`) and `checks`, each with `check`, `status`, `message` and, for a problem, `fix`. |

The probes run on whichever node the scheduler picks, so they don't prove that every node has the VM runtime. They don't check `privileged_without_host_devices` or block volumes, which Docker workspaces need. The rest of this page covers those.

## Kubernetes

The chart uses `ValidatingAdmissionPolicy` from `admissionregistration.k8s.io/v1` and the pod `appArmorProfile` field, so the cluster needs Kubernetes 1.30 or later. `update_workspace` resizes a running workspace's CPU and memory in place on Kubernetes 1.33 or later, where in-place pod resize is on by default; on an older cluster every size change restarts the pod. hatch's end-to-end test runs on the Kubernetes version that kind v0.33.0 installs by default.

## agent-sandbox

hatch runs each workspace as an [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) `Sandbox`. Install agent-sandbox v1.0.14 or later, with its extensions, before the chart:

```sh
kubectl apply --server-side \
  -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.14/sandbox.yaml \
  -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.14/extensions.yaml
kubectl -n agent-sandbox-system rollout status deploy/agent-sandbox-controller --timeout=180s
```

`sandbox.yaml` is required. `extensions.yaml` adds `SandboxTemplate`, `SandboxWarmPool`, and `SandboxClaim`, which the `request_workspace` tool needs.

## A VM runtime

hatch treats every workspace as hostile, so workspaces run under a VM runtime such as [Kata Containers](https://katacontainers.io), not under runc on the node's kernel. Install the runtime and its `RuntimeClass` on every node that may run workspaces. The chart's `isolation.runtimeClassName` defaults to `kata`.

A Docker workspace's daemon runs as a privileged container. Under Kata, its privilege stops at the VM's kernel only if the container runtime sets `privileged_without_host_devices = true` for the Kata handler. Without it, the runtime passes every host device into the VM, and a hostile workspace gets the node's disks and devices.

kata-deploy sets it. A hand-written containerd or CRI-O config may not, and the chart can't check it. On each node, look for the setting in the Kata runtime's section of `containerd config dump`, or of `crio config` on CRI-O:

```toml
[plugins."io.containerd.grpc.v1.cri".containerd.runtimes.kata]
  privileged_without_host_devices = true
```

!!! note "Not tested under Kata"
    hatch's end-to-end test runs on kind, which can't run Kata. It stands in a RuntimeClass whose handler is runc. That proves the admission rules and that a Docker workspace's daemon is its own. It doesn't prove the Kata isolation. Docker under Kata was checked by hand, on Kata with Longhorn volumes.

A Docker workspace keeps its images on a raw block volume (`volumeMode: Block`), because overlayfs can't use the virtiofs share through which Kata passes a filesystem volume into the VM. The cluster's default StorageClass must provision block volumes. Longhorn, Ceph RBD and most cloud block CSI drivers do. local-path and NFS don't, and a Docker workspace's `docker` claim stays `Pending` on them.

GPU workspaces need a GPU RuntimeClass of their own, either Kata with GPU passthrough or the NVIDIA container runtime under runc. See [GPU workspaces](gpu.md).

For a test cluster without a VM runtime, install with `isolation.allowRunc=true`. Workspaces then share the node's kernel, and Docker workspaces are refused. See [Isolation](isolation.md#testing-without-a-vm-runtime).

## arm64 nodes

hatch's images are published for `linux/amd64` and `linux/arm64`, so the gateway, the API, the idler, and workspaces run on either. The images the chart runs from other projects (BuildKit, crane), the Docker daemon that hatch's `docker` image builds on, and the workspace image's Node.js and uv have both too. On arm64 nodes, check these:

- **KVM.** Kata releases ship arm64 builds, and kata-deploy installs them, but a VM runtime needs hardware virtualization. Each node that runs workspaces needs `/dev/kvm`. Bare-metal arm64 servers have it. Many cloud arm64 virtual machines don't, because they don't offer nested virtualization; use a bare-metal instance type there.
- **The RuntimeClass name.** Not every Kata handler exists on arm64; the confidential computing ones are x86 only. After installing Kata, run `kubectl get runtimeclass` and set `isolation.runtimeClassName` to one that exists.
- **Workspace images.** Every image in `images.allowed` needs an arm64 variant. `build_image` builds for the architecture of the node its Job runs on, so in a cluster that mixes amd64 and arm64 nodes a built image may not run on the node a workspace lands on.
- **Choosing an architecture.** A workspace runs on any node unless its creator sets `arch` to `amd64` or `arm64`, which adds a `kubernetes.io/arch` node selector to its pod. The API lists nodes to find which architectures can run workspaces, through ClusterRole `hatch-api-nodes.<namespace>`, which grants only `list` on nodes. The web app offers the choice only when both have nodes.

!!! note "Not tested on arm64"
    CI's end-to-end test runs on amd64 only. The arm64 images were built, their binaries started, and `scripts/workspace-smoke.sh` passed on an arm64 machine, but hatch hasn't run on an arm64 cluster, under Kata or runc.

## A network plugin that enforces NetworkPolicy

The chart's NetworkPolicy keeps workspaces away from the Kubernetes API, the nodes, and each other. Kubernetes enforces a NetworkPolicy only when the cluster's network plugin supports it. Calico, Cilium, and kind's default kindnet do. Flannel alone doesn't. Without enforcement, every workspace can reach everything in the cluster.

## Pod Security admission

Docker workspaces run a privileged container. Image builds run a container with `Unconfined` seccomp and AppArmor profiles. Pod Security's `baseline` and `restricted` levels refuse both. If the release namespace enforces either level and you want Docker workspaces or builds, label it `privileged`:

```sh
kubectl label namespace hatch pod-security.kubernetes.io/enforce=privileged
```

The chart's own admission policy then decides which pods may be privileged or unconfined. See [Isolation](isolation.md#admission).

!!! note "Not run by the end-to-end test"
    kind doesn't enforce Pod Security by default, so this label isn't exercised there. Talos and some managed clusters enforce `baseline` by default.

## Tools on your machine

`kubectl`, `helm`, `jq`, and `ssh-keygen`, plus a clone of [the hatch repository](https://github.com/Harville-Labs/hatch). The chart isn't published to a Helm repository yet.
