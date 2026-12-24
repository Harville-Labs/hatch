# Install

This page installs hatch into the namespace `hatch`, creates a User and a workspace, and connects to it. First run `scripts/preflight.sh` from a clone of the repository. It checks the cluster against the [prerequisites](prerequisites.md#check-the-cluster) and says how to fix each problem.

The gateway, the hatch API, the idler, every workspace, and every `User` live in one namespace.

## 1. Create the namespace and the keys

Run these from a clone of the hatch repository at the release you install, here `v0.1.8`:

```sh
git clone --branch v0.1.8 https://github.com/Harville-Labs/hatch.git
cd hatch
scripts/preflight.sh   # add --allow-runc on a test cluster without a VM runtime
kubectl create namespace hatch
scripts/create-keys.sh hatch
```

`scripts/create-keys.sh` makes three ed25519 key pairs and stores them in three Secrets:

| Secret | Holds |
|---|---|
| `hatch-gateway-keys` | The gateway's host key, the upstream private key the gateway signs in to workspaces and the API with, and the API's public host key. |
| `hatch-workspace-keys` | The upstream public key, which every workspace's sshd accepts. |
| `hatch-api-keys` | The API's host key and the upstream public key. |

Helm can't write OpenSSH public keys, so the chart doesn't make these. The script refuses to overwrite a Secret that exists. Each workspace makes its own host key on first start.

## 2. Install the chart

Each release publishes the chart to `oci://ghcr.io/harville-labs/charts/hatch`, with its version and its images' tags set to the release:

```sh
helm install hatch oci://ghcr.io/harville-labs/charts/hatch --version 0.1.8 -n hatch
```

The chart version has no `v`; the images it runs are tagged `v0.1.8`. The [releases page](https://github.com/Harville-Labs/hatch/releases) lists each version and what changed. To run an unreleased commit, install `charts/hatch` from a clone instead; its images use the `latest` tag that `main` publishes (see [Upgrading](upgrading.md#run-an-unreleased-commit)).

The defaults expect a RuntimeClass named `kata`. To reach the gateway from outside the cluster and have the MCP server report that address, write a values file:

```yaml
gateway:
  service:
    type: LoadBalancer
api:
  sshHost: hatch.example.com
  sshPort: 22
isolation:
  deniedCIDRs:
    pods: [10.244.0.0/16]
    services: [10.96.0.0/12]
```

Set `deniedCIDRs` to your cluster's pod and Service ranges. Then install with it:

```sh
helm install hatch oci://ghcr.io/harville-labs/charts/hatch --version 0.1.8 -n hatch -f values.yaml
```

Every value is in the [values reference](values.md).

!!! note "What the end-to-end test runs"
    `test/e2e/run.sh` installs from the clone with `helm upgrade --install hatch charts/hatch -n hatch --wait` and `--set isolation.runtimeClassName= --set isolation.allowRunc=true`, because kind can't run Kata. The LoadBalancer values above and an install from the OCI chart weren't run.

## 3. Create a User

Copy [examples/user.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/user.yaml), put your public key in `spec.sshKeys`, and set a quota:

```yaml
apiVersion: hatch.harville.dev/v1alpha1
kind: User
metadata:
  name: ada
spec:
  sshKeys:
    - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA... ada@laptop
  quota:
    workspaces: 3
    cpu: "8"
    memory: 16Gi
    storage: 100Gi
```

See [Users and quotas](users.md).

## 4. Create a workspace

Copy [examples/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/workspace.yaml). Set its `hatch.harville.dev/owner` label to your User's name. Set `runtimeClassName` to the chart's `isolation.runtimeClassName`, or delete the line if you installed with `isolation.allowRunc=true`. Then create both:

```sh
kubectl -n hatch apply -f user.yaml -f workspace.yaml
kubectl -n hatch wait --for=condition=Ready sandbox/dev --timeout=180s
```

A User can also create workspaces through the [MCP server](../use/mcp.md), from the chart's own template.

## 5. Connect

Without a LoadBalancer, port-forward the gateway Service. Pin the gateway's host key, then connect:

```sh
kubectl -n hatch port-forward svc/hatch-gateway 2222:22 &
echo "[127.0.0.1]:2222 $(kubectl -n hatch get secret hatch-gateway-keys -o jsonpath='{.data.ssh_host_ed25519_key\.pub}' | base64 -d)" >>~/.ssh/known_hosts
ssh -o IdentitiesOnly=yes -i ~/.ssh/id_ed25519 -p 2222 dev@127.0.0.1
```

You should get a shell as `hatch` in `/home/hatch`. If you're refused, see [Troubleshooting](troubleshooting.md).

## What the chart installs

| Object | Purpose |
|---|---|
| Deployment and Service `hatch-gateway` | sshpiperd with the hatch plugin. The Service listens on port 22, ClusterIP by default. |
| Deployment and Service `hatch-api` | The MCP server. It accepts only the gateway's upstream key. |
| Deployment `hatch-idler` | Suspends idle workspaces. Only with `idler.enabled`. |
| Deployment, Service, ConfigMap and NetworkPolicy `hatch-egress`, NetworkPolicy `hatch-workspaces-limited` | The [egress proxy](egress.md) and the limit that sends workspaces through it. Only with `egress.enabled`. |
| Ingress `hatch-api` | The [MCP over HTTPS](mcp-https.md) endpoint. Only with `api.http.enabled` and `api.http.ingress.enabled`. |
| ConfigMap `hatch-api` | The API's settings, the workspace template, and the image build Job template. |
| ConfigMap `hatch-workspace-sshd` | The workspace sshd config. |
| CRD `users.hatch.harville.dev` | The `User` type. |
| NetworkPolicy `hatch-workspaces` | Workspace network isolation. |
| ValidatingAdmissionPolicies `hatch-workspace-pods.hatch`, `hatch-workspace-sandboxes.hatch` | Workspace pod isolation. |
| ServiceAccounts, Roles, and RoleBindings | Each component's permissions, in the release namespace only. |

Images come from `ghcr.io/harville-labs/hatch/{gateway,api,egress,workspace}`, built for `linux/amd64` and `linux/arm64` (see [arm64 nodes](prerequisites.md#arm64-nodes)). Only a release publishes images. They are tagged with the release, such as `v0.1.8`, and `latest` names the newest one. CI signs each one; [Verify images](verify.md) shows how to check it.

## Build a workspace image with more agent CLIs

The published workspace image has Codex (Apache-2.0) and OpenCode (MIT). Claude Code and Antigravity CLI have no license that lets hatch redistribute them, and T3 Code's build contains two SDKs that don't either, so a workspace downloads each of those into its home volume when it first needs it. If their terms allow your use, build an image that has them, for your own registry, with these build arguments:

| Build argument | Adds | Adds about |
|---|---|---|
| `WITH_CLAUDE=true` | Claude Code | 330 MB |
| `WITH_T3=true` | T3 Code | 550 MB |
| `WITH_ANTIGRAVITY=true` | Antigravity CLI | 380 MB |

Each is `false` by default, and takes only `true` or `false`. From a clone of the release you run:

```sh
docker build -f images/workspace/Dockerfile --build-arg WITH_CLAUDE=true \
  -t registry.example.com/hatch/workspace:v0.1.8-claude .
docker push registry.example.com/hatch/workspace:v0.1.8-claude
```

Keep the repository private: pushing the image anywhere others can pull it redistributes the CLIs. Add the image to [`images.allowed`](values.md#images), and name it when you create a workspace. A workspace given an image is [pinned to it](upgrading.md#upgrade-workspaces), so build and move to a new one with each hatch release.

Each CLI's version is pinned, and its download is checked against a hash in the repository. A copy a user installs in their home directory still wins.

!!! note "What was tested"
    An amd64 image with all three was built on an Ubuntu stand-in for the Debian base and ran each CLI's `--version` as the workspace user. The self-update of each image copy can't write to the image: `claude update` warns and suggests `claude install`, `agy update` stops with an error, and `t3 update` wasn't tried with a network that reaches its releases. Each CLI still starts. The arm64 downloads match their hashes, but no arm64 image was built with them.
