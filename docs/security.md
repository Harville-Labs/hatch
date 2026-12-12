# Security

This page describes who hatch trusts, what it protects against, and what it doesn't. It is written from the code and the chart at the time of writing. Each claim names the check that enforces it, so you can verify it yourself. The mechanisms are listed in [Isolation](operate/isolation.md).

## Who hatch trusts

| Party | Trusted to |
|---|---|
| Cluster administrators | Write `User` objects, Sandboxes, the chart's values, and the release namespace. Anyone who can write a User can give a key access to that User's workspaces. |
| The gateway | Authenticate every login. It holds the upstream private key, which signs in to every workspace and to the hatch API. |
| The hatch API | Act for whichever User the gateway names. It trusts the gateway's choice completely. |
| The container runtime and Kata | Keep a workspace inside its VM. |
| The network plugin | Enforce the NetworkPolicy. |
| Users | Nothing beyond their own workspaces. |
| Workspaces and everything in them | Nothing. Every workspace is treated as hostile, including the agent, its tools, and any image it builds. |

## What hatch protects against

### Logging in to someone else's workspace

- The gateway accepts public keys only. It registers no password, keyboard-interactive, or `none` callback. Enforced by `TestPluginOffersPublicKeyAuthOnlyAndVerifiesHostKeys`.
- A login is refused before anything wakes unless the Sandbox exists, is labeled `hatch.harville.dev/workspace=true`, and its `hatch.harville.dev/owner` label names a User whose `spec.sshKeys` holds the key. A key line with options never authorizes. Enforced by `TestDecide`, `TestObserveOwner`, `TestParseKeys`, and `TestConnectRefusesWithoutWaking`.
- Usernames are parsed as DNS labels before any Kubernetes call.

### Waking a workspace with only a public key

Public keys aren't secret. If knowing one were enough to wake a workspace, anyone could keep someone else's workspace running. The gateway wakes a sleeping workspace only on the second consecutive offer of one key on a connection, which sshpiperd makes only after it has verified the client's signature. Enforced by `TestConnectWakesOnlyAfterTheSameKeyIsOfferedTwiceInARow` and the end-to-end test, which shows a client holding only the public key is refused and the workspace stays asleep.

The rule rests on sshpiperd v1.6.3's behavior, read from its source: a one-entry key cache, and plugin errors returned as partial success. A sshpiperd upgrade needs a recheck.

### Posing as another workspace

Each workspace makes its own host key on first start and keeps it on its home volume. The gateway pins the key it sees on the first login in the Sandbox's `hatch.harville.dev/host-key` annotation and requires it on every later login. A pod with a different key is refused, and the refusal doesn't replace the pin. Enforced by `TestVerifyHostKeyPinsTheFirstKeyAndThenRequiresIt`, `TestPinHostKeyNeverReplacesAPin`, and the end-to-end test.

### Reaching the cluster from a workspace

- Workspaces get no ServiceAccount token. Admission refuses a workspace pod that mounts one.
- The NetworkPolicy blocks the Kubernetes API, the nodes, the pod and Service ranges, the metadata address, and other workspaces. Only the gateway and the idler can connect in.
- Admission refuses host namespaces and `hostPath` volumes for every pod in the namespace, and a workspace pod without the VM runtime.

Enforced by `prove_isolation` in `test/e2e/isolation.sh`, against an unlabeled control pod that can reach those targets.

### Escaping to the node

Workspaces run under the VM runtime, so a workspace's kernel is not the node's. A privileged container, such as a Docker workspace's daemon, is admitted only under that runtime. Its privilege stops at the VM's kernel only when the runtime sets `privileged_without_host_devices = true`. See [Prerequisites](operate/prerequisites.md#a-vm-runtime).

### Seeing or changing another User's workspaces through MCP

Every MCP tool acts only on the caller's workspaces. A workspace another User owns is reported as missing, with the same error as one that doesn't exist. The caller is the one User whose `sshKeys` hold the client's key, and a key listed by two Users is refused. Enforced by `TestAnotherUsersWorkspaceIsInvisible`, `TestKeyOwner`, and `test/e2e/mcp.sh`.

The API accepts only the gateway's upstream key and serves only MCP sessions: a shell command is refused. The gateway checks the API's host key against `api_host_key.pub`. Enforced by `TestOnlyTheGatewayKeyMayConnect`, `TestACommandIsRefused`, and `TestVerifyHostKeyPinsTheAPIToItsConfiguredKey`.

### Running another User's image, or an image from anywhere

Workspaces run images from `images.allowed`, or the caller's own builds from `<images.buildRepository>/<caller>`, pinned by digest. A registry resolves a digest only in the repository it was pushed to, so one User can't run another's build. Enforced by `TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed` and `test/e2e/build.sh`.

### Leaking registry credentials to a build

Dockerfile `RUN` steps run in a BuildKit container that holds no credentials. Only the separate push container mounts `images.pushSecret`. Enforced by `TestBuildJobIsIsolatedLikeAWorkspace`.

### A workspace suspending someone else's

A workspace reports its own idleness, and the idler asks each workspace at the IP of the pod its Sandbox controls, not an address from Sandbox status. A report can only suspend the workspace that sent it. The idler treats reports as hostile: a 3-second timeout, a 1 KiB body, no redirects, and no proxy. Enforced by `TestRound` and `TestHTTPProbeRefusesHostileAnswers`.

## What hatch doesn't protect against

### Anything the workspace itself does

hatch doesn't limit what runs inside a workspace. Workspaces reach the internet, so an agent can send anything in its workspace anywhere. If you put a secret in a workspace, assume the agent and its tools can read it and send it out.

### The workspace's own sshd

sshd runs as the `hatch` user, so a workspace's own processes can replace it. A built image can replace it too: the base check follows the `FROM` chain only. Neither matters across Users, because the boundary is the gateway, which authenticates the owner's key, and the NetworkPolicy, which lets only the gateway reach port 2222. It means the stock sshd config is not a security control.

### A workspace lying about being idle

A workspace can claim to be busy and stay awake, using its owner's quota. It can claim to be idle and go to sleep. A workspace whose image doesn't serve the report never sleeps for idleness.

### An agent you gave MCP access to

An agent with the MCP server can do anything you can: create workspaces up to your quota, change their images, and delete them with their home volumes. `delete_workspace`'s `confirm` field guards against mistakes, not against an agent that means it. The tools carry `destructiveHint` so a client can ask you first. Whether it asks is the client's choice.

### Your private key

hatch never sees your private key, and doesn't need to. If a workspace gets your key, it can log in to all your workspaces and act as you through MCP. Don't copy your key into a workspace, and don't forward your SSH agent to one.

### A compromised gateway or API

The gateway holds the key that signs in to every workspace and to the API, and it can patch any Sandbox in the namespace. The API can create Sandboxes and Jobs in the namespace. Admission still refuses host namespaces, `hostPath`, and privileged containers outside the VM runtime for every pod in the namespace. Anything else either component could do, it could do to every User.

### Denial of service

The quota caps each User's workspaces, CPU, memory, and storage, but only through the MCP server. The gateway doesn't read it, and workspaces an administrator creates with `kubectl` aren't checked. Builds don't count against it: each User runs one build at a time, limited to 2 CPU and 4Gi. Use a Kubernetes `ResourceQuota` for a hard cap on the namespace.

### Cluster DNS

Workspaces can query cluster DNS, so they can learn Service names and addresses. They can't connect to them.

### Clusters that don't meet the prerequisites

Every protection on this page assumes the [prerequisites](operate/prerequisites.md). Without NetworkPolicy enforcement, a workspace can reach the Kubernetes API and every pod. Under `isolation.allowRunc`, a workspace shares the node's kernel, and a build runs untrusted code with `Unconfined` seccomp and AppArmor on it. With `deniedCIDRs` that don't match your cluster's ranges, workspaces reach what you meant to block.

### Things hatch doesn't do

- It doesn't record sessions or commands.
- It doesn't rotate the gateway, upstream, or API keys. To rotate them, delete the three Secrets and rerun `scripts/create-keys.sh`. Clients must then pin the new gateway host key.
- It has no audit log of MCP calls beyond the Kubernetes API server's own audit log of the changes they make.

## Host keys

You pin one host key, the gateway's, for every workspace. The gateway pins each workspace's own key for you. If you expect a workspace's key to change, for example after its home volume was replaced, delete the annotation and the next login pins the new key:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/host-key-
```

## Reporting a vulnerability

Don't put the details in a public issue. The repository doesn't take private vulnerability reports through GitHub yet. Open an [issue](https://github.com/Harville-Labs/hatch/issues) that asks for a private contact, and leave the details out of it.
