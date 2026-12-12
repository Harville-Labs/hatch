# Security

This page describes who hatch trusts, what it protects against, and what it doesn't. It is written from the code and the chart at the time of writing. Each claim names the check that enforces it, so you can verify it yourself. The mechanisms are listed in [Isolation](operate/isolation.md).

<figure markdown="span">
  [![Trust zones: workspaces each in a Kata VM, reachable only from the gateway on 2222, the idler on 8222 and the API on 8223, blocked from each other and from the Kubernetes API, nodes and metadata address, with internet egress and opt-in model servers. Red boxes name the control behind each line.](assets/diagrams/security.svg)](assets/diagrams/security.svg)
  <figcaption>The trust zones, and what enforces each boundary.</figcaption>
</figure>

## Who hatch trusts

| Party | Trusted to |
|---|---|
| Cluster administrators | Write `User` objects, Sandboxes, the chart's values, and the release namespace. Anyone who can write a User can give a key access to that User's workspaces. |
| The gateway | Authenticate every login. It holds the upstream private key, which signs in to every workspace and to the hatch API. |
| The hatch API | Act for whichever User the gateway names, or the token maps to. It trusts the gateway's choice completely. |
| The OpenID Connect provider, when MCP over HTTPS is on | Sign people in and sign their tokens. Whoever controls the provider, or its signing key, can act as any User whose `spec.oidc` names it. |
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
- The NetworkPolicy blocks the Kubernetes API, the nodes, the pod and Service ranges, the metadata address, other workspaces, and the hatch API. In the cluster, a workspace reaches only DNS and the gateway's SSH port. Only the gateway, the idler, and the hatch API (for desktop screenshots) can connect in.
- Admission refuses host namespaces and `hostPath` volumes for every pod in the namespace, and a workspace pod without the VM runtime.

Enforced by `prove_isolation` in `test/e2e/isolation.sh`, against an unlabeled control pod that can reach those targets.

### Escaping to the node

Workspaces run under the VM runtime, so a workspace's kernel is not the node's. A privileged container, such as a Docker workspace's daemon, is admitted only under that runtime. Its privilege stops at the VM's kernel only when the runtime sets `privileged_without_host_devices = true`. See [Prerequisites](operate/prerequisites.md#a-vm-runtime).

### Reading another User's credentials

A User's credentials live in Secret `hatch-env-<user>`. A workspace the MCP server creates mounts only its owner's, and no tool input can name a Secret. Admission refuses any pod that uses a `hatch-env-<user>` Secret without the label `hatch.harville.dev/owner=<user>`, a Sandbox whose pod's owner label differs from its own, and a warm pool template that uses one or sets an owner. The Sandbox holds the Secret's name, not its values, and the API's Role can't read Secrets. Enforced by `TestAWorkspaceMountsOnlyItsOwnersEnvironmentSecret` and `prove_env` in `test/e2e/env.sh`.

<figure markdown="span">
  [![The hatch API names Secret hatch-env-ada in ada's Sandbox. ada's pod mounts it at /etc/hatch/env, and profile.sh exports each key in every SSH session. Admission refuses the Secret in warm pool templates and in pods not labeled owner: ada.](assets/diagrams/credentials.svg)](assets/diagrams/credentials.svg)
  <figcaption>How a User's credentials reach their sessions, and only theirs.</figcaption>
</figure>

### Seeing or changing another User's workspaces through MCP

Every MCP tool acts only on the caller's workspaces. A workspace another User owns is reported as missing, with the same error as one that doesn't exist. The caller is the one User whose `sshKeys` hold the client's key, or the owner of the one workspace whose MCP key it is. A key listed twice is refused. Enforced by `TestAnotherUsersWorkspaceIsInvisible`, `TestKeyCaller`, and `test/e2e/mcp.sh`.

### A workspace's MCP key

Each workspace `create_workspace` makes holds a key to the MCP server that acts as its owner. It is a new trust edge: code in the workspace can do anything its owner can through MCP, without the owner's private key.

<figure markdown="span">
  [![An agent in workspace dev runs ssh hatch-mcp with its own key. The gateway maps the key to ada, from dev, and the API creates workspace web with a new key Secret owned by its Sandbox.](assets/diagrams/workspace-mcp.svg)](assets/diagrams/workspace-mcp.svg)
  <figcaption>An agent in one workspace starts another, as the same owner.</figcaption>
</figure>

- The gateway accepts it only for the reserved user `hatch`. It refuses it for every workspace login, the workspace's own included, because a workspace login checks only the owner User's `sshKeys`.
- Only that workspace's pod mounts it. Admission refuses any other pod that uses the Secret, and any warm pool template.
- It stops working when the workspace's Sandbox is deleted, because the gateway looks it up on the Sandbox. Rotating replaces it, and deleting the annotation revokes it.
- A call can't delete the workspace it comes from. Quota caps how many workspaces a chain of agents can start.
- The API logs each session's workspace. It never logs the key.

Enforced by `TestKeyCaller`, `TestConnectRefusesAWorkspacesMCPKeyForEveryWorkspaceLogin`, `TestAWorkspaceMountsOnlyItsOwnMCPKey`, `TestAWorkspaceKeyActsAsItsOwnerButCantDeleteItsOwnWorkspace`, and `prove_workspace_mcp` in `test/e2e/workspace-mcp.sh`.

The API accepts only the gateway's upstream key and serves only MCP sessions: a shell command is refused. The gateway checks the API's host key against `api_host_key.pub`. Enforced by `TestOnlyTheGatewayKeyMayConnect`, `TestACommandIsRefused`, and `TestVerifyHostKeyPinsTheAPIToItsConfiguredKey`.

### The HTTPS endpoint's tokens

When `api.http.enabled` is on, the API serves MCP over Streamable HTTP and acts as an OAuth resource server. It issues no tokens. On every request it checks the token's signature against the issuer's published keys (JWKS, found through the issuer's discovery document), the issuer, the audience, and the expiry. It then acts as the one User whose `spec.oidc` names the token's issuer and subject.

- It maps the subject (`sub`), not the email. A provider never reassigns a subject, while an email can change hands.
- It refuses an identity that no User maps, or that two Users map.
- Only an administrator writes Users, so an agent can't map itself to another account. The API may only `get` and `list` Users.
- Every refused token gets the same `401` with a `WWW-Authenticate` header that points at the protected resource metadata. The reason goes only to the debug log, and the token is never logged.
- Request bodies stop at 1 MiB, and an idle MCP session ends after 30 minutes.

Enforced by `TestHTTPRefusesEveryBadTokenAlike`, `TestHTTPActsAsTheUserTheTokenMapsTo`, `TestIdentityOwner`, `TestHTTPRefusesABodyOverTheLimit`, and `prove_http` in `test/e2e/http.sh`.

The end-to-end test uses a test issuer over plain HTTP. TLS comes from the Ingress, and hatch doesn't check that the endpoint is served over HTTPS. The CRD accepts an `http://` issuer so the test can run. Use HTTPS for both in production.

### Running another User's image, or an image from anywhere

Workspaces run images from `images.allowed`, or the caller's own builds from `<images.buildRepository>/<caller>`, pinned by digest. A registry resolves a digest only in the repository it was pushed to, so one User can't run another's build. Enforced by `TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed` and `test/e2e/build.sh`.

### Leaking registry credentials to a build

Dockerfile `RUN` steps run in a BuildKit container that holds no credentials. Only the separate push container mounts `images.pushSecret`. Enforced by `TestBuildJobIsIsolatedLikeAWorkspace`.

### A workspace suspending someone else's

A workspace reports its own idleness, and the idler asks each workspace at the IP of the pod its Sandbox controls, not an address from Sandbox status. A report can only suspend the workspace that sent it. The idler treats reports as hostile: a 3-second timeout, a 1 KiB body, no redirects, and no proxy. Enforced by `TestRound` and `TestHTTPProbeRefusesHostileAnswers`.

## What hatch doesn't protect against

### Anything the workspace itself does

hatch doesn't limit what runs inside a workspace. Workspaces reach the internet, so an agent can send anything in its workspace anywhere. If you put a secret in a workspace, its owner's credentials Secret included, assume the agent and its tools can read it and send it out.

### Model servers you open to workspaces

`isolation.modelEndpoints` lets every workspace and build reach the listed model servers on the listed ports. The NetworkPolicy can't tell users apart, so one user's workspace can call a server another user's key was meant for, and can send it anything its API accepts. Protect the server with its own API key and limits. See [Reach self-hosted model servers](operate/isolation.md#reach-self-hosted-model-servers).

### The workspace's own sshd

sshd runs as the `hatch` user, so a workspace's own processes can replace it. A built image can replace it too: the base check follows the `FROM` chain only. Neither matters across Users, because the boundary is the gateway, which authenticates the owner's key, and the NetworkPolicy, which lets only the gateway reach port 2222. It means the stock sshd config is not a security control.

### A workspace lying about being idle

A workspace can claim to be busy and stay awake, using its owner's quota. It can claim to be idle and go to sleep. A workspace whose image doesn't serve the report never sleeps for idleness.

### An agent you gave MCP access to

An agent with the MCP server can do anything you can: create workspaces up to your quota, change their images, and delete them with their home volumes. `delete_workspace`'s `confirm` field guards against mistakes, not against an agent that means it. The tools carry `destructiveHint` so a client can ask you first. Whether it asks is the client's choice.

### A stolen token

A token is a bearer credential. Anyone who holds an unexpired one can act as its User until it expires. hatch doesn't revoke tokens. To cut off a person at once, delete `spec.oidc` from their User, and disable them at the provider.

Failures look the same in content, not strictly in time: a validly signed token for an unmapped identity costs the API one more call to list Users.

### Your private key

hatch never sees your private key, and doesn't need to. If a workspace gets your key, it can log in to all your workspaces and act as you through MCP. Don't copy your key into a workspace, and don't forward your SSH agent to one.

### A compromised gateway or API

The gateway holds the key that signs in to every workspace and to the API, and it can patch any Sandbox in the namespace. The API can create Sandboxes, Jobs, and workspace MCP key Secrets in the namespace, and admission refuses any other Secret it creates. Admission still refuses host namespaces, `hostPath`, and privileged containers outside the VM runtime for every pod in the namespace. Anything else either component could do, it could do to every User.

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
- It has no setting to print the API's debug log, which holds why a token was refused.

## Host keys

You pin one host key, the gateway's, for every workspace. The gateway pins each workspace's own key for you. It also drops the `hostkeys-00@openssh.com` message a workspace's sshd sends after login, so OpenSSH's `UpdateHostKeys` never sees a workspace's key and never warns `server gave bad signature`. If you expect a workspace's key to change, for example after its home volume was replaced, delete the annotation and the next login pins the new key:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/host-key-
```

## Reporting a vulnerability

Don't put the details in a public issue. Report it privately through [GitHub's private vulnerability reporting](https://github.com/Harville-Labs/hatch/security/advisories/new) instead. The [security policy](https://github.com/Harville-Labs/hatch/blob/main/SECURITY.md) says which versions get fixes, what counts as a hatch vulnerability, and how quickly to expect an answer.
