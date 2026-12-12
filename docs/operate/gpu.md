# GPU workspaces

A GPU size gives a workspace one or more GPUs, for CUDA builds, machine learning, or a game on its desktop. hatch doesn't install anything on your nodes. You choose how a GPU reaches a pod, give that a RuntimeClass, and name the RuntimeClass in a size. hatch then requests the GPU, counts it against the User's quota, and admits the RuntimeClass only for pods that request a GPU.

There are two ways to give a pod a GPU, and they isolate it very differently:

| | VM passthrough (Kata) | NVIDIA container runtime (runc) |
|---|---|---|
| Where the workspace runs | In its own VM with its own kernel, like every other workspace | On the node's kernel |
| Where the NVIDIA driver runs | In the VM. The node loads none for that GPU. | On the node, shared by every GPU pod there |
| Docker in the workspace | Yes | No: admission refuses privileged containers outside a VM |
| GPUs per node | Every GPU on the node goes to one VM | Each GPU to one pod |
| Node setup | IOMMU, the GPU bound to `vfio-pci`, a Kata build with NVIDIA support | The NVIDIA driver and container toolkit |
| Values | `isolation.gpuRuntimeClassNames` | `isolation.runcGPURuntimeClassNames` and `isolation.allowRuncGPU=true` |

Use passthrough when your GPUs support it. Use runc only for Users you would trust with a shell on the node.

## Sizes

A GPU size adds `gpu`, how many GPUs the workspace container requests and is limited to, and `runtimeClassName`, one of the GPU RuntimeClasses:

```yaml
isolation:
  runtimeClassName: kata
  gpuRuntimeClassNames: [kata-qemu-nvidia-gpu]
workspaces:
  gpuResource: nvidia.com/pgpu
  sizes:
    small: {cpu: "1", memory: 2Gi, requests: {cpu: 500m}}
    gpu: {cpu: "4", memory: 16Gi, gpu: 1, runtimeClassName: kata-qemu-nvidia-gpu}
```

`workspaces.gpuResource` is the extended resource the GPU's device plugin advertises. It is `nvidia.com/gpu` for NVIDIA's device plugin, the default, and `nvidia.com/pgpu` for its sandbox device plugin. One resource name serves every GPU size, so a cluster runs one of the two modes for GPU sizes.

Every other size keeps running under `isolation.runtimeClassName`. Changing a workspace to or from a GPU size with `update_workspace` changes its RuntimeClass, and its pod restarts.

The hatch API refuses to start when a size asks for a GPU without a listed RuntimeClass, names a RuntimeClass without a GPU, or asks for a negative number. The chart refuses to render when a GPU RuntimeClass is also `isolation.runtimeClassName`, and when `isolation.runcGPURuntimeClassNames` is set without `isolation.allowRuncGPU`.

## Quota

`spec.quota.gpu` on a User caps the GPUs across their workspaces. It is optional, and a User without it may have no GPU. `get_quota` reports it, and the size guide in `create_workspace` and `update_workspace` lists each size's GPUs and whether it runs in a VM. See [Users and quotas](users.md#quotas).

## Admission

With a GPU RuntimeClass listed, admission in the release namespace refuses:

- A pod under a GPU RuntimeClass that sets no `workspaces.gpuResource` limit. A GPU RuntimeClass is not a way around the VM.
- A workspace pod under any RuntimeClass but `isolation.runtimeClassName` and the GPU RuntimeClasses.
- A privileged container under any RuntimeClass but `isolation.runtimeClassName` and `isolation.gpuRuntimeClassNames`. The handler of each must set `privileged_without_host_devices = true`, as for [the VM runtime](prerequisites.md#a-vm-runtime).

`create_workspace` and `update_workspace` refuse Docker on a size whose RuntimeClass runs no VM, rather than leave a workspace whose pod admission refuses.

## VM passthrough with Kata

Kata starts the workspace's VM with the GPU attached through VFIO, and the NVIDIA driver loads inside the VM. The node gives the GPU up entirely.

- **Runtime.** Kata's `kata-qemu-nvidia-gpu` handler, installed by `kata-deploy`. The `-snp` and `-tdx` variants are for confidential computing. Kata supports cold-plug only: the GPU is attached when the VM starts ([Kata: NVIDIA GPU passthrough](https://kata-containers.github.io/kata-containers/use-cases/NVIDIA-GPU-passthrough-and-Kata-QEMU)).
- **GPU Operator.** Run it with `sandboxWorkloads.enabled=true` and `sandboxWorkloads.mode=kata`, and label each passthrough node `nvidia.com/gpu.workload.config=vm-passthrough`. Its VFIO manager binds the GPUs to `vfio-pci`, and its sandbox device plugin advertises them as `nvidia.com/pgpu` ([GPU Operator: Kata Containers](https://docs.nvidia.com/datacenter/cloud-native/gpu-operator/26.7/deploy-kata-containers.html)).
- **Node.** Virtualization and the IOMMU on in the firmware and kernel (`intel_iommu=on` or `amd_iommu=on`), and no NVIDIA driver loaded on the node. Every device in the GPU's IOMMU group goes to `vfio-pci` with it ([Linux VFIO](https://docs.kernel.org/driver-api/vfio.html)).
- **One mode per node.** A passthrough node serves only VMs. It can't also give GPUs to runc pods ([GPU Operator: KubeVirt](https://docs.nvidia.com/datacenter/cloud-native/gpu-operator/latest/gpu-operator-kubevirt.html)).
- **Supported GPUs.** Kata's NVIDIA reference stack names data center Hopper and Blackwell GPUs. Other GPUs may work, untested by NVIDIA or hatch.
- **Images.** Kata's NVIDIA guest doesn't support musl-based images such as Alpine.

On Talos, the only Kata GPU extension is `kata-containers-nvidia-gpu-snp`, which needs an AMD SEV-SNP host and a GPU with confidential computing on ([siderolabs/extensions](https://github.com/siderolabs/extensions/tree/main/container-runtime/kata-containers-nvidia-gpu-snp)). Talos binds a GPU to `vfio-pci` with [`PCIDriverRebindConfig`](https://docs.siderolabs.com/talos/v1.13/reference/configuration/hardware/pcidriverrebindconfig.md).

### Laptop GPUs

A laptop's discrete GPU is usually a poor candidate for passthrough. Many hybrid (Optimus) laptops without a display multiplexer keep the GPU's video BIOS in the system firmware rather than on the card, and passthrough then needs a ROM file given to QEMU. Kata's runtime doesn't pass one ([kata-containers `qemu.go`](https://github.com/kata-containers/kata-containers/blob/main/src/runtime/virtcontainers/qemu.go)). Users report reset and power problems on these GPUs as well. These reports come from forums, not from NVIDIA. If your GPUs are in laptops, plan on runc, or test passthrough on one node first.

## NVIDIA container runtime under runc

The NVIDIA container toolkit hands the container the node's GPU device nodes and driver libraries. The pod runs under runc on the node's kernel and talks to the node's NVIDIA kernel module.

- **Install.** The NVIDIA driver and container toolkit on the node, and the GPU Operator or NVIDIA's device plugin to advertise `nvidia.com/gpu`. The RuntimeClass is usually `nvidia` ([GPU Operator](https://docs.nvidia.com/datacenter/cloud-native/gpu-operator/latest/getting-started.html)). On Talos, use the `nonfree-kmod-nvidia-production` and `nvidia-container-toolkit-production` extensions and install the GPU Operator with its driver and toolkit off ([Talos: NVIDIA GPU](https://docs.siderolabs.com/talos/v1.13/configure-your-talos-cluster/hardware-and-drivers/nvidia-gpu-proprietary.md)).
- **Values.** List the RuntimeClass in `isolation.runcGPURuntimeClassNames` and set `isolation.allowRuncGPU=true`.

What it gives up:

- **The VM.** A kernel exploit in a GPU workspace reaches the node and every pod on it. The NetworkPolicy and admission rules still apply, but nothing stands between the workspace and the node's kernel.
- **The driver.** Every GPU workspace on a node shares the node's NVIDIA kernel module, a large attack surface.
- **The toolkit.** It runs on the node with privilege when the container starts. It has had container escapes, such as [CVE-2025-23266](https://nvd.nist.gov/vuln/detail/CVE-2025-23266). Keep it patched.
- **Docker.** A GPU workspace under runc can't run Docker, because its daemon would be root on the node.

Give a runc GPU size only to Users you trust that far. Keep GPU nodes for GPU work: a taint that GPU pods tolerate keeps ordinary workspaces off them. hatch's workspace template sets no toleration, so add one in your copy of [charts/hatch/files/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/files/workspace.yaml) if you taint.

## A desktop with hardware OpenGL

A desktop workspace draws with Mesa's software renderer, GPU or not. Using the GPU for OpenGL needs more than the GPU:

- **VirtualGL.** The desktop's X server, Xvnc, has no GPU. VirtualGL's EGL back end renders an app's OpenGL on the GPU through its DRI device and sends the frames to Xvnc, with no second X server: `vglrun -d egl0 <app>` ([VirtualGL 3.0](https://groups.google.com/g/virtualgl-announce/c/0JFYephxF20)). The workspace image doesn't include VirtualGL.
- **Under runc**, the container needs the driver's graphics libraries. The toolkit mounts them only when `NVIDIA_DRIVER_CAPABILITIES` includes `graphics`; its default is `utility,compute` ([container toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/docker-specialized.html)).
- **Under Kata passthrough**, NVIDIA's guest image is built for compute and video and leaves out EGL, OpenGL, and Vulkan, so hardware OpenGL needs a custom guest ([kata-containers `nvidia_rootfs.sh`](https://github.com/kata-containers/kata-containers/blob/main/tools/osbuilder/rootfs-builder/nvidia/nvidia_rootfs.sh)).

hatch doesn't set up any of this yet. [#75](https://github.com/Harville-Labs/hatch/issues/75) tracks it. CUDA and other compute work in a GPU workspace need none of it.

## Check it

`test/e2e/run.sh` proves the hatch side on kind, which has no GPU. Its `prove_gpu` step advertises a fake `nvidia.com/gpu` on the node with a node status patch and stands in a runc RuntimeClass for the GPU one. It shows admission allows the GPU RuntimeClass only with a GPU and refuses a privileged container under it, a GPU workspace schedules and counts against the User's quota, and Docker on that size is refused. It doesn't run a GPU, the NVIDIA runtime, or Kata.
