# Users and quotas

A `User` is a person who may own workspaces. You create one per person in the release namespace. Only administrators should be able to write Users: a key in a User is lasting access to every workspace it owns, and a quota is the only cap on what it can create. Nothing in hatch writes Users. The gateway and the API may only read them.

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
| `spec.oidc.issuer`, `spec.oidc.subject` | Optional. The person's OpenID Connect issuer and `sub` claim, for [MCP over HTTPS](mcp-https.md#map-each-person-to-a-user). Without them, the User reaches the API over SSH only. |
| `spec.quota.workspaces` | How many workspaces the User may own. |
| `spec.quota.cpu`, `spec.quota.memory` | The total CPU and memory limits across the User's workspaces. |
| `spec.quota.storage` | The total size of the User's workspace volumes. |

All four quota fields are required. The CRD is [charts/hatch/crds/hatch.harville.dev_users.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/crds/hatch.harville.dev_users.yaml).

Give each key to one User only. The MCP server refuses a key that two Users list, because it can't tell who is calling. The gateway still lets the key into workspaces whose owner lists it.

## Ownership

A workspace belongs to the User named in its Sandbox's `hatch.harville.dev/owner` label. The gateway lets a key into a workspace only when the owner's `sshKeys` hold it. The MCP server shows each User only the workspaces they own.

To give a workspace to someone else, change the label:

```sh
kubectl -n hatch label --overwrite sandbox dev hatch.harville.dev/owner=grace
```

The end-to-end test doesn't run this command. The workspace's pinned host key stays, so the new owner connects without a re-pin.

To take away a person's access, delete the key from their User, or delete the User. A User's workspaces stay until you delete them.

## Quotas

The MCP server checks the quota in `create_workspace`, `request_workspace`, and `update_workspace`. It counts:

- **Workspaces:** every Sandbox the User owns.
- **CPU and memory:** each container's limit, or its request when it has no limit, across every workspace. A Docker workspace's daemon counts. Quota counts limits, not the requests the scheduler reserves, so it caps what a User may use, not what fits on the nodes. See [Sizes](values.md#sizes).
- **Storage:** the volume claims of every workspace. A Docker workspace's image volume counts.

A change is refused only when it raises a total past the quota. Lowering a quota never blocks shrinking a workspace, and a User over a lowered quota keeps what they have. Agents see their quota and these totals with the read-only `get_quota` tool.

The quota is not a Kubernetes `ResourceQuota`. The gateway doesn't read it, and nothing checks a workspace an administrator creates with `kubectl`. Image builds don't count against it. Use a `ResourceQuota` on the namespace for a hard cap.

## Warm pools for `request_workspace`

`request_workspace` claims a ready workspace from a `SandboxWarmPool`. Pools are the administrator's: agents can claim from them but can't create them. A pool's `SandboxTemplate` must:

- Label its pod `hatch.harville.dev/workspace: "true"`. Without the label, admission refuses to mark the claimed Sandbox as a workspace, and `request_workspace` deletes the claim.
- Set `networkPolicyManagement: Unmanaged`, so that the chart's NetworkPolicy is the only one that applies.

This pool, from the end-to-end test, keeps one workspace ready from the spec of `examples/workspace.yaml`:

```yaml
apiVersion: extensions.agents.x-k8s.io/v1beta1
kind: SandboxTemplate
metadata:
  name: fast
spec:
  networkPolicyManagement: Unmanaged
  # podTemplate and volumeClaimTemplates, copied from the spec of examples/workspace.yaml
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
