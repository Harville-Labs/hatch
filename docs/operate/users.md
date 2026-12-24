# Users and quotas

A `User` is a person who may own workspaces. You create one per person in the release namespace. Only administrators should be able to write Users with `kubectl`: a key in a User is lasting access to every workspace it owns, and a quota is the only cap on what it can create. When the [web app](web.md) is on, each person may add and remove their own `spec.sshKeys` there, and an agent may add a computer's key with `connect_computer`, which records it in `spec.computers` with an expiry; quota, `spec.oidc`, labels, and annotations stay yours. The gateway only reads Users. Each person may also make and revoke API tokens, whose hashes go in `spec.apiTokens`, and save workspace templates, which the API keeps in `spec.templates`. The API patches only a caller's `spec.sshKeys`, `spec.computers`, `spec.apiTokens` and `spec.templates`, and admission refuses any other change it tries.

## The User object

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

| Field | Meaning |
|---|---|
| `metadata.name` | A DNS label: at most 63 lowercase letters, digits, or `-`. A workspace names its owner in a label, so the name must fit one. |
| `spec.sshKeys` | At least one public key, one `authorized_keys` line each, without options: `<type> <base64> [comment]`. Allowed types are `ssh-ed25519`, `sk-ssh-ed25519@openssh.com`, `ecdsa-sha2-nistp256`, `-nistp384`, `-nistp521`, `sk-ecdsa-sha2-nistp256@openssh.com`, and `ssh-rsa`. A line with options such as `from=` is refused. |
| `spec.templates` | Optional. The person's saved [templates](../use/templates.md), at most 32: each a `name` and any of `create_workspace`'s settings (`image`, `size`, `disk`, `ttl`, `docker`, `desktop`, `arch`, `remoteControl`, `repo`, `branch`, `setup`). The API writes it when the person saves or deletes one. You can write it too, to give a person or a team's Users a shared setup; the API checks a template when it is used. If you manage Users with a GitOps tool, leave this field out of their manifests, or the tool may undo the person's changes. |
| `spec.computers` | Written by the API, not by hand. One entry per computer `connect_computer` connected: `name`, the `fingerprint` of its key in `spec.sshKeys`, `origin`, `connectedAt` and `expiresAt`. The gateway refuses that key from `expiresAt` on. |
| `spec.oidc.issuer`, `spec.oidc.subject` | Optional. The person's OpenID Connect issuer and `sub` claim, for [MCP over HTTPS](mcp-https.md#map-each-person-to-a-user). Without them, the User reaches the API over SSH only. |
| `spec.quota.workspaces` | How many workspaces the User may own. |
| `spec.quota.cpu`, `spec.quota.memory` | The total CPU and memory limits across the User's workspaces. |
| `spec.quota.storage` | The total size of the User's workspace volumes. |
| `spec.quota.gpu` | Optional. How many GPUs the User's workspaces may have in total. Without it, none. See [GPU workspaces](gpu.md). |

The first four quota fields are required. The CRD is [charts/hatch/crds/hatch.harville.dev_users.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/crds/hatch.harville.dev_users.yaml).

Give each key to one User only. The MCP server refuses a key that two Users list, because it can't tell who is calling. The gateway still lets the key into workspaces whose owner lists it.

## Ownership

A workspace belongs to the User named in its Sandbox's `hatch.harville.dev/owner` label. The gateway lets a key into a workspace only when the owner's `sshKeys` hold it. The MCP server shows each User only the workspaces they own.

A workspace the MCP server creates, and the examples, also carry the owner label on the pod template, because it picks the owner's [credentials Secret](#give-a-user-credentials). Admission refuses a Sandbox whose two owner labels differ. To give a workspace to someone else, run `kubectl -n hatch edit sandbox dev` and change three values together: `metadata.labels`, `spec.podTemplate.metadata.labels`, and the `env` volume's `secretName` (`hatch-env-grace`). The change reaches the pod the next time it starts, so put the workspace to sleep and wake it.

The end-to-end test doesn't move a workspace; it checks that admission refuses changing only the Sandbox's label. The workspace's pinned host key stays, so the new owner connects without a re-pin.

To take away a person's access, delete the key from their User, or delete the User. A User's workspaces stay until you delete them. With [`logins.enabled`](values.md#logins), their login volume `hatch-login-<user>` is owned by the User, so Kubernetes deletes it with the User.

## Give a user credentials

Agents need provider credentials such as `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, or `GEMINI_API_KEY`, and often a git token. When the [web app](web.md) is on, people set their own under **Credentials**. Otherwise put them in a Secret named `hatch-env-<user>` in the release namespace. Each key becomes an environment variable in every SSH session in that user's workspaces:

```sh
kubectl -n hatch create secret generic hatch-env-ada \
  --from-literal=ANTHROPIC_API_KEY=sk-ant-... \
  --from-literal=GH_TOKEN=github_pat_...
```

<figure markdown="span">
  [![The hatch API names Secret hatch-env-ada in ada's Sandbox. ada's pod mounts it at /etc/hatch/env, and profile.sh exports each key in every SSH session. Admission refuses the Secret in warm pool templates and in pods not labeled owner: ada.](../assets/diagrams/credentials.svg)](../assets/diagrams/credentials.svg)
  <figcaption>How a User's credentials reach their sessions, and only theirs.</figcaption>
</figure>

- **Who gets it.** A workspace mounts its owner's Secret only, read-only at `/etc/hatch/env`, one file per key. The MCP server picks the Secret from the caller, and no tool input can name another. Admission refuses any pod that uses a `hatch-env-<user>` Secret unless the pod is labeled `hatch.harville.dev/owner=<user>`.
- **Where it shows.** The Sandbox names the Secret, never its values, and no MCP tool reports it. Values reach the workspace through the volume, not the pod's environment.
- **Changes.** The Secret is optional: a User without one gets no variables. Changes reach new SSH sessions within about a minute, with no restart. A process already running keeps the values it started with. To revoke a credential, delete the key or the Secret, then rotate the credential at its provider, because the workspace may have kept a copy.
- **Key names.** A key must be a shell variable name: letters, digits, and `_`, not starting with a digit. Other keys are skipped. A key such as `PATH` replaces the session's value; the web app refuses to set it.
- **Set from the web app.** The API creates the Secret as type `Opaque` with the label `hatch.harville.dev/owner=<user>`, and adds that label to a Secret you made. Admission refuses the API writing a `hatch-env-<user>` Secret of another type or without that label, so give yours type `Opaque` (`kubectl create secret generic` does).
- **Several users, one credential.** Each user needs their own Secret. Copy a shared value into each, or keep it in one place with a tool such as reflector or External Secrets.

A workspace you write by hand needs the volume and the pod label too. Copy them from [examples/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/workspace.yaml) and change `ada`. A workspace requested from a warm pool gets no credentials, because its pod starts before anyone owns it.

Everything in a workspace can read these values, including the agent and any code it runs. See [Security](../security.md#anything-the-workspace-itself-does).

## Quotas

hatch checks the quota when a workspace is created, requested, updated, or woken, by the MCP tools, the web app, or a login through the gateway. It counts:

- **Workspaces:** every Sandbox the User owns, asleep ones included.
- **CPU and memory:** each container's limit, or its request when it has no limit, across every workspace that is awake. A Docker workspace's daemon counts. Quota counts limits, not the requests the scheduler reserves, so it caps what a User may use, not what fits on the nodes. See [Sizes](values.md#sizes).
- **Storage:** the volume claims of every workspace, asleep ones included. A Docker workspace's image volume counts.
- **GPUs:** each container's `workspaces.gpuResource` limit, across every workspace that is awake.

A change is refused only when it raises a total past the quota. Lowering a quota never blocks shrinking a workspace, and a User over a lowered quota keeps what runs; a workspace that sleeps then wakes only if it fits. Agents see their quota and these totals with the read-only `get_quota` tool.

The quota is not a Kubernetes `ResourceQuota`. Nothing checks a workspace an administrator creates with `kubectl` or wakes by setting `spec.operatingMode`. The gateway and the API each check on their own, so a login and a tool call that wake two workspaces in the same moment can pass the quota by one workspace. So can a login that wakes one while `update_workspace` restarts another. A workspace past its `ttl` has no pod but counts as awake until you put it to sleep or delete it. Image builds don't count against it. Use a `ResourceQuota` on the namespace for a hard cap.

## Warm pools for `request_workspace`

`request_workspace` claims a ready workspace from a `SandboxWarmPool`. Pools are the administrator's: agents can claim from them but can't create them. A pool's `SandboxTemplate` must:

- Label its pod `hatch.harville.dev/workspace: "true"`. Without the label, admission refuses to mark the claimed Sandbox as a workspace, and `request_workspace` deletes the claim.
- Set `networkPolicyManagement: Unmanaged`, so that the chart's NetworkPolicy is the only one that applies.
- Leave out the `hatch.harville.dev/owner` pod label and the `env` volume and mount. Whoever claims the workspace would get that user's credentials, so admission refuses a template with them.

This pool, from the end-to-end test, keeps one workspace ready from the spec of `examples/workspace.yaml`, without its owner:

```yaml
apiVersion: extensions.agents.x-k8s.io/v1beta1
kind: SandboxTemplate
metadata:
  name: fast
spec:
  networkPolicyManagement: Unmanaged
  # podTemplate and volumeClaimTemplates, copied from the spec of examples/workspace.yaml,
  # without the hatch.harville.dev/owner pod label and the env volume and mount
---
apiVersion: extensions.agents.x-k8s.io/v1beta1
kind: SandboxWarmPool
metadata:
  name: fast
spec:
  replicas: 1
  sandboxTemplateRef:
    name: fast
```

A claimed workspace counts against the claiming User's quota, and is deleted, home volume included, when its ttl ends.
