# How a login works

hatch has three components besides the workspaces, and an optional fourth. They all run in the release namespace.

| Component | Does |
|---|---|
| Gateway (`hatch-gateway`) | sshpiperd with the hatch plugin. Authenticates every login, wakes workspaces, and pipes connections to them or to the API. |
| hatch API (`hatch-api`) | The MCP server. Reachable through the gateway over SSH, and over HTTPS with OAuth when `api.http.enabled` is on. |
| Idler (`hatch-idler`) | Asks each running workspace how long it has been idle, and suspends those past their timeout. |
| Egress proxy (`hatch-egress`) | Optional. Connects workspaces that have an allow list to the domains on it, and adds secrets they can't read. See [Limit egress](operate/egress.md). |

<figure markdown="span">
  [![Your laptop or agent app reaches the gateway over SSH. The gateway wakes workspaces and pipes each session to a workspace pod in its own Kata VM. The hatch API serves MCP, and the idler suspends idle workspaces.](assets/diagrams/architecture.svg)](assets/diagrams/architecture.svg)
  <figcaption>The components and what each one talks to.</figcaption>
</figure>

## Logging in to a workspace

1. `ssh dev@<gateway>` reaches sshpiperd, which asks the hatch plugin where to send the login.
2. The plugin reads `Sandbox/dev` in its namespace. It refuses the login unless the Sandbox is labeled `hatch.harville.dev/workspace=true`, its `hatch.harville.dev/owner` label names a `User`, and the client's key is one of that User's `sshKeys`.
3. If the workspace is running, the plugin sends the connection on.
4. If the workspace is asleep, the plugin answers the first offer of the key with a partial success. sshpiperd verifies the client's signature, and the client offers the same key again. Only then does the plugin set the Sandbox's `operatingMode` to `Running` and watch it until its pod is ready, for up to 90 seconds.
5. The plugin pipes the connection to the pod's sshd on port 2222, as user `hatch`. It signs in with the gateway's upstream key, which the workspace's sshd trusts.
6. The plugin checks the workspace's host key against the one pinned in the Sandbox's `hatch.harville.dev/host-key` annotation. On the first login, it pins the key the pod presents.

Only public keys are accepted, at the gateway and at the workspace.

<figure markdown="span">
  [![Sequence: the client offers key K, the gateway reads the Sandbox and its owner User, answers the first offer with partial success, and wakes the workspace only after the client signs and offers K a second time. It then pipes SSH to the pod and checks its pinned host key. Later the idler reads the pod's idle time and suspends it; the home volume stays.](assets/diagrams/ssh-login.svg)](assets/diagrams/ssh-login.svg)
  <figcaption>A login that wakes a sleeping workspace, and the idler putting it back to sleep.</figcaption>
</figure>

### Why the second offer

sshpiperd asks the plugin about a key before it knows whether the client holds the private key: clients often ask "would you accept this key?" before signing. If the plugin woke a workspace on that question, anyone who knew a public key could wake its workspace. sshpiperd caches one key per connection and treats a plugin error as a partial success, so the plugin wakes only on the second consecutive offer of one user and key, which sshpiperd makes only after verifying a signature.

A client that offers several keys never makes two consecutive offers of one key. That is why `IdentitiesOnly yes` matters. An attacker could interleave keys the same way, so the rule isn't relaxed to help such clients.

## Calling the MCP server

1. `ssh -T hatch@<gateway>` reaches the plugin with the reserved username `hatch`.
2. The plugin finds the one `User` whose `sshKeys` hold the client's key. It refuses a key that no User or more than one User lists.
3. The plugin pipes the session to the hatch API's SSH server as that User, signing in with the upstream key. It checks the API's host key against `api_host_key.pub` in `hatch-gateway-keys`.
4. The API accepts only the upstream key, refuses commands, terminals, and subsystems, and speaks MCP over the session as the User the gateway named.

<figure markdown="span">
  [![Sequence: the harness runs ssh -T hatch@gateway, the gateway finds the one User whose sshKeys hold the key, and pipes the session to the hatch API as that User with the upstream key, checking the API's host key.](assets/diagrams/mcp-ssh.svg)](assets/diagrams/mcp-ssh.svg)
  <figcaption>MCP over SSH.</figcaption>
</figure>

Over HTTPS, a client sends an OpenID Connect token with each request to `/mcp`. The API checks the token and acts as the one `User` whose `spec.oidc` names its issuer and subject. See [Security](security.md#the-https-endpoints-tokens).

<figure markdown="span">
  [![Sequence: the client gets a 401 that points at the protected resource metadata, reads it, signs in at the OpenID Connect provider, and sends the token. The API checks it against the provider's keys and maps its issuer and subject to one User.](assets/diagrams/mcp-https.svg)](assets/diagrams/mcp-https.svg)
  <figcaption>MCP over HTTPS with OAuth. hatch checks tokens and issues none.</figcaption>
</figure>

The API runs as one replica. It serializes each User's changes in memory, so two concurrent creates can't both pass the quota.

## Going to sleep

1. The workspace image runs `hatch-activity` under tini, and `hatch-activity` runs sshd.
2. Every 10 seconds, `hatch-activity` lists the pod's processes. The workspace is busy while any process besides PID 1, `hatch-activity`, and sshd's listener shows up in two samples in a row.
3. It serves `{"idleSeconds": N}` on port 8222.
4. Every `idler.interval`, the idler lists the workspaces, asks each running one for its report at the IP of the pod its Sandbox controls, and sets `spec.operatingMode: Suspended` on those idle past their timeout.
5. A running workspace whose pod runs other images than its Sandbox names, such as one that follows the default after an upgrade, restarts once nothing has used it for `idler.updateAfter`. The idler suspends it with the `hatch.harville.dev/restarting` annotation, and on a later round, once the pod has stopped, sets it `Running` again and removes the annotation.

agent-sandbox then deletes the pod. The home volume stays, and the next login wakes the workspace.
