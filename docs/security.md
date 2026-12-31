# Security

This page describes who hatch trusts, what it protects against, and what it doesn't. It is written from the code and the chart at the time of writing. Each claim names the check that enforces it, so you can verify it yourself. The mechanisms are listed in [Isolation](operate/isolation.md).

<figure markdown="span">
  [![Trust zones: workspaces each in a Kata VM, reachable only from the gateway on 2222, the idler on 8222 and the API on 8223, blocked from each other and from the Kubernetes API, nodes and metadata address, with internet egress and opt-in model servers. Red boxes name the control behind each line.](assets/diagrams/security.svg)](assets/diagrams/security.svg)
  <figcaption>The trust zones, and what enforces each boundary.</figcaption>
</figure>

## Who hatch trusts

| Party | Trusted to |
|---|---|
| Cluster administrators | Write `User` objects, Sandboxes, the chart's values, and the release namespace. Anyone who can write a User can give a key access to that User's workspaces. A User's quota and OIDC identity are theirs alone. |
| The gateway | Authenticate every login. It holds the upstream private key, which signs in to every workspace and to the hatch API. |
| The hatch API | Act for whichever User the gateway names, or the token maps to. It trusts the gateway's choice completely. |
| The OpenID Connect provider, when MCP over HTTPS is on | Sign people in and sign their tokens. Whoever controls the provider, or its signing key, can act as any User whose `spec.oidc` names it. |
| The CI platforms in `api.ci.rules`, such as GitHub Actions and GitLab | Sign their jobs' identity tokens truthfully. Whoever controls such an issuer, or its signing key, can act as any User a rule for that issuer names, on the workspace routes. |
| The container runtime and Kata | Keep a workspace inside its VM. |
| The network plugin | Enforce the NetworkPolicy. |
| Operators | See every User and workspace, and sleep, wake or delete any workspace. |
| Users | Nothing beyond their own workspaces, their own `spec.sshKeys`, and their own `hatch-env-<user>` Secret. |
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

### Sending data out, when egress is limited

With the chart's `egress.enabled`, a workspace with an allow list reaches only the gateway and the `hatch-egress` proxy, by NetworkPolicy, and has no DNS. The proxy finds the workspace from the connection's source address through the Kubernetes API, refuses what it can't identify, and dials only listed domains at public addresses. The secrets it adds are in a Secret only it mounts; admission refuses a workspace pod that uses one. From inside a limited workspace, the MCP tools only read, sleep, wake and reconnect, and no workspace can change any workspace's `egress`. Enforced by the tests in `internal/egress`, `TestIdentifyNamesAWorkspaceOnlyWhenItsPodIsCertain`, `TestAWorkspaceCantLoosenWhatItReaches`, and `prove_egress` in `test/e2e/egress.sh`.

### Escaping to the node

Workspaces run under the VM runtime, so a workspace's kernel is not the node's. A privileged container, such as a Docker workspace's daemon, is admitted only under that runtime. Its privilege stops at the VM's kernel only when the runtime sets `privileged_without_host_devices = true`. See [Prerequisites](operate/prerequisites.md#a-vm-runtime).

### Reading another User's credentials

A User's credentials live in Secret `hatch-env-<user>`. A workspace the MCP server creates mounts only its owner's, and no tool input can name a Secret. Admission refuses any pod that uses a `hatch-env-<user>` Secret without the label `hatch.harville.dev/owner=<user>`, a Sandbox whose pod's owner label differs from its own, and a warm pool template that uses one or sets an owner. The Sandbox holds the Secret's name, not its values, and the API's Role can't `get`, `list`, or `watch` Secrets. Enforced by `TestAWorkspaceMountsOnlyItsOwnersEnvironmentSecret` and `prove_env` in `test/e2e/env.sh`.

A User sets and removes their own variables through the web app's `/api/env` routes, which act on the caller's `hatch-env-<user>` only, named from the session or token, never from the request. The API writes the Secret with a create or a merge patch and answers with the names only. A patch answer holds the whole Secret, so the API does see the values of the Secret it just wrote, in memory; it never returns or logs them. Names that hatch, sshd, or the shell set in every session are refused. Enforced by `TestEnvValuesAreNeverReturnedByAnyRoute`, `TestAnEnvNameHatchReservesIsRefused`, and `prove_web_self_service` in `test/e2e/web.sh`.

<figure markdown="span">
  [![The hatch API names Secret hatch-env-ada in ada's Sandbox. ada's pod mounts it at /etc/hatch/env, and profile.sh exports each key in every SSH session. Admission refuses the Secret in warm pool templates and in pods not labeled owner: ada.](assets/diagrams/credentials.svg)](assets/diagrams/credentials.svg)
  <figcaption>How a User's credentials reach their sessions, and only theirs.</figcaption>
</figure>

### Reading another User's agent login

With `logins.enabled`, a User's Claude Code login lives on their own volume, PersistentVolumeClaim `hatch-login-<user>`, owned by their User and deleted with it. A workspace the MCP server creates or updates mounts only its owner's claim, and no tool input can name one. Admission refuses any pod that uses a `hatch-login-<user>` claim without the label `hatch.harville.dev/owner=<user>`, and a warm pool template that uses one. It lets the hatch API create only claims named `hatch-login-<user>`, labeled with and owned by User `<user>`, that name no existing volume and copy no data. Enforced by `TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume`. `prove_logins` in `test/e2e/logins.sh` checks the admission rules against live policies but hasn't passed yet.

A ReadWriteMany volume such as Longhorn's is served over NFS on the cluster network, and the node, not the pod, mounts it. The workspace NetworkPolicy keeps workspaces out of the pod, Service and node ranges in `isolation.deniedCIDRs`, which hold every in-cluster NFS export, so a workspace can't mount another User's volume itself. Like the rest of hatch's network isolation, that depends on a CNI that enforces NetworkPolicy.

Every program in a User's workspaces can read and replace that User's login, as it can their credentials.

### Your GitHub and GitLab tokens

With `logins.enabled`, a forge you link on the Account page leaves its token on your login volume, `hatch-login-<you>`, in `~/.config/gh/hosts.yml` or `~/.config/glab-cli/config.yml`, in plain text: workspaces have no keyring. Every workspace you own binds those directories, so **anyone with a shell in any of your workspaces, every agent included, can read the token and act as you** on that forge until you revoke it.

| Forge | Token | Scopes |
|---|---|---|
| GitHub | GitHub CLI's OAuth token, asked for with `--expiring=false` so it never refreshes | `repo`, `read:org`, `gist`, `workflow`: every repository you can reach, private ones included, your organizations and teams, your gists, and Actions workflow files |
| GitLab | A personal access token you make and paste in | `api`, `write_repository`: the whole API as you, and pulling and pushing over HTTPS. hatch refuses a token without both |

The token never leaves the volume and the login pod. The API, the web app and MCP see only the account name and host. A pasted GitLab token passes through the API to `glab`'s stdin and is never logged or returned, even in an error, and gh's one-time code goes only to the owner's web app, never to a log, a state file or MCP. The `git_logins` tool reports whether each forge is linked and can't start a sign-in. Enforced by `TestAGitHubLinkShowsTheDeviceCodeOnlyToTheOwnerAndRecordsTheAccountAndHost`, `TestAGitLabTokenLinksThroughTheLoginPodAndIsNeverLoggedOrReturned`, `TestAnAgentLearnsOnlyWhetherEachForgeIsLinkedAndNeverStartsASignIn` and `scripts/workspace-smoke.sh`.

To revoke a token, select **Sign out** on the Account page: it runs `gh auth logout`, which revokes the GitHub CLI token, or deletes the GitLab token through `DELETE /personal_access_tokens/self`, and removes the link from every workspace. You can also revoke it yourself, which works even if hatch is down: on GitHub, **Settings → Applications → Authorized OAuth Apps → GitHub CLI → Revoke**; on GitLab, **Preferences → Access tokens**, then revoke the `hatch` token. A **Re-link** doesn't revoke the token it replaces.

### Your model servers' keys

A [model server](use/harnesses/opencode.md#use-a-model-you-serve-yourself) you add on the Account page keeps its API key in your credentials, Secret `hatch-env-<you>`, as `HATCH_MODEL_<NAME>_KEY`. Every session exports it, so **anyone with a shell in your workspaces, every agent included, can read it**, as they can any credential. The OpenCode config hatch writes beside it, `HATCH_OPENCODE_CONFIG`, names the variable and never holds the key. The API may only create and patch that Secret, never read it, and keeps nothing of a patch's answer but the variable names and the annotation. It records each server's name, URL, models and whether it has a key in the Secret's `hatch.harville.dev/model-servers` annotation. The web app, the API's answers and the Credentials list never show the key.

The hatch API never fetches a model server's URL itself, since it can reach what workspaces can't. To list a server's models, it starts a probe Job, `hatch-models-<you>`, whose pod carries the workspace label, so the workspace NetworkPolicy and admission rules hold it. It runs the workspace image under the workspace RuntimeClass with no ServiceAccount token. Before it connects, it waits up to 10 seconds for the Kubernetes API to stop answering it, which shows the NetworkPolicy holds it: a policy engine such as kube-network-policies learns of a new pod only after the pod starts and lets its first connections through. It takes the key from your Secret by reference, sends it only to the URL you gave, follows no redirect, and gives up after 10 seconds. It reports only the model IDs it read and a short reason, through its termination message, which the API parses as hostile. A probe can reach nothing a workspace of yours can't already reach. Enforced by `TestAModelServerGoesToEveryWorkspaceWithItsKeyOnlyInTheEnvironment`, `TestTheAPIRefusesABadModelServerAndExplainsAFailedCheck`, `TestTheAPIRefusesAProbeResultThatIsntOne`, `TestAProbeWaitsUntilThePolicyBlocksTheClusterAPI`, `scripts/workspace-smoke.sh` and `prove_web_model_servers` in `test/e2e/modelservers.sh`.

### Seeing or changing another User's workspaces through MCP

Every MCP tool acts only on the caller's workspaces. A workspace another User owns is reported as missing, with the same error as one that doesn't exist. The caller is the one User whose `sshKeys` hold the client's key, or the owner of the one workspace whose MCP key it is. A key listed twice is refused. Enforced by `TestAnotherUsersWorkspaceIsInvisible`, `TestKeyCaller`, and `test/e2e/mcp.sh`.

### Operators

The Users named in the chart's `api.operators` see every User and workspace through `/api/admin`, and can sleep, wake or delete any workspace. Everyone else gets `403` from those routes, whatever the web app shows. An operator sees each User's quota and use, how many keys and computers they have and when a key last logged in, never a key, fingerprint, OIDC identity, sign-in token or credential. An operator can't open, log in to, or read the logs or desktop of another User's workspace, and can't change a User. The API logs every operator action, done or refused, with the operator's name at info level. Enforced by `TestOnlyAnOperatorSeesEveryWorkspaceAndUser`, `TestTheOperatorViewNeverReturnsASecret`, `TestFleetUsersCountsUsageAsAdmitDoesAndShowsNoKey`, `TestAnOperatorSleepsWakesAndDeletesAnotherUsersWorkspaceAndEachActionIsAudited` and `prove_web_operator` in `test/e2e/operator.sh`.

An operator's session is as strong as their sign-in: a stolen operator cookie or token can delete anyone's workspace. Keep the list short.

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

### Keys an agent adds for a computer

`connect_computer` adds a key to your User from an MCP session, so an agent can connect the computer it runs on. The computer makes the key itself and sends only its public half; the private key never reaches hatch.

- Each such key belongs to one named computer and expires, after 30 days by default and at most 90. The gateway refuses a new login with it from its expiry on, without anyone removing it. Connecting the same computer again replaces its key.
- A key already in your User without a computer, such as one you pasted into the web app, can't be claimed by a computer, so `connect_computer` can't put an expiry on it or remove it.
- A session from inside a workspace, which uses that workspace's MCP key, can't connect or disconnect computers. Otherwise code in one workspace could give itself, or anyone, a key to all of them. An administrator can allow it with `api.computersFromWorkspaces`. A computer connected that way records the workspace in its origin.
- Nor can such a session set or delete credentials, or add or remove model servers: every workspace gets them, so a variable such as `LD_PRELOAD` or a model server's URL set from one workspace would reach code in the others. No setting allows it. Enforced by `TestASessionFromInsideAWorkspaceCantChangeWhatEveryWorkspaceGets`.
- Each computer records the MCP client that connected it, as the client named itself, and when. A client can name itself anything, so the origin is a hint, not proof.

### Revoked keys end their sessions

The gateway remembers which key each open SSH session signed in with: the last key it accepted on that connection, which is the one the client signs with. Every 30 seconds it reads who may log in now, and ends each session whose key no longer could: removed, expired, or now another User's. This covers every key, a computer's or one added by hand, and sessions to the hatch API too. So a revoked or expired key's sessions end within about a minute, not only its next login. A session to a workspace that was deleted, or that now belongs to someone else, ends the same way.

The gateway ends a session through sshpiperd's admin API, which the gateway image turns on at `127.0.0.1:2224` without TLS. Only processes in the gateway pod reach it, and they already hold the gateway's upstream key, which opens every workspace. The admin API can also stream a session's terminal output to whoever connects to it.

### When a key last logged in

When a session starts, the gateway records the time in its User's `status.keysLastUsed`, under the key's fingerprint, at most once an hour per key, so the time can be up to an hour old. Its Role may `patch` `users/status` and nothing else of a User. The status subresource keeps the gateway out of the spec, and the API out of the status. A workspace's MCP key is no User's key, so its logins aren't recorded. The web app's **Account** page shows each computer's last login.

Enforced by `TestConnectingAComputerAddsItsKeyWithAnExpiry`, `TestReconnectingAComputerReplacesItsKeyInsteadOfAddingOne`, `TestConnectRefusesAKeyAddedWithoutAnExpiryAndABadName`, `TestAnExpiredComputersKeyOpensNoWorkspace`, `TestAWorkspaceSessionConnectsComputersOnlyWhenTheChartAllowsIt`, and `prove_computers` in `test/e2e/computers.sh`.

### The HTTPS endpoint's tokens

When `api.http.enabled` is on, the API serves MCP over Streamable HTTP and acts as an OAuth resource server. It issues no tokens. On every request it checks the token's signature against the issuer's published keys (JWKS, found through the issuer's discovery document), the issuer, the audience, and the expiry. It then acts as the one User whose `spec.oidc` names the token's issuer and subject.

- It maps the subject (`sub`), not the email. A provider never reassigns a subject, while an email can change hands.
- It refuses an identity that no User maps, or that two Users map.
- Only an administrator writes Users, so an agent can't map itself to another account. The API may only `get` and `list` Users.
- Every refused token gets the same `401` with a `WWW-Authenticate` header that points at the protected resource metadata. The reason goes only to the debug log, and the token is never logged.
- Request bodies stop at 1 MiB, and an idle MCP session ends after 30 minutes.

Enforced by `TestHTTPRefusesEveryBadTokenAlike`, `TestHTTPActsAsTheUserTheTokenMapsTo`, `TestIdentityOwner`, `TestHTTPRefusesABodyOverTheLimit`, and `prove_http` in `test/e2e/http.sh`.

The end-to-end test uses a test issuer over plain HTTP. TLS comes from the Ingress, and hatch doesn't check that the endpoint is served over HTTPS. The CRD accepts an `http://` issuer so the test can run. Use HTTPS for both in production.

### CI jobs' identity tokens

With `api.ci.rules`, the web API also takes the identity token a GitHub Actions or GitLab CI job gets from its platform. No hatch secret is stored in the repository or the CI settings.

- The API chooses the issuer by the token's unverified `iss` claim, then checks the signature against that issuer's published keys, the issuer, the audience, and the expiry, as it checks any token. The audience must be the origin of `api.http.url`, so a token a job asked for another service doesn't work on hatch.
- The token acts as the User of the first rule whose issuer and claims it matches. Each claim must be a string equal to the rule's value. A token no rule matches gets `401`, and the reason goes only to the debug log. The chart's default is no rules, which trusts no job.
- Every rule must pin a repository, project, owner, group, or subject claim, so no rule trusts every job that GitHub or GitLab signs for. A rule can't name `api.http.issuer`.
- A job's token reaches only the workspace routes: list, create, read, change, wake, sleep, wait for, and delete workspaces, and read their logs and Remote Control state. Keys, credentials, logins, sign-ins, the desktop stream, the operator routes, and MCP all refuse it, even when its User is an operator. A job therefore can't give itself an SSH key that outlives its token.
- The API logs every request a job's token makes at info level, allowed or refused, with the User, method, path, issuer, and the job's repository or project, ref, environment, workflow, run, and job claims. It never logs the token or the actor's name.

Enforced by `TestMatch`, `TestValidate`, `TestACIJobsTokenDrivesItsUsersWorkspaces`, `TestCITokensNoRuleMatchesGet401`, `TestACIJobsTokenCantChangeKeysCredentialsOrOtherUsers`, `TestTheMCPEndpointRefusesACIJobsToken`, and `prove_ci` in `test/e2e/ci.sh`.

### The web app's session

When `api.web.enabled` is on, the API runs the OAuth authorization code flow for the browser as a confidential client, with PKCE (S256), a `state`, and a `nonce`. It still issues no tokens: the session is the provider's own ID token and refresh token.

- Two cookies hold the flow and the session. `hatch_login` holds the `state`, the PKCE verifier, and the `nonce` for 10 minutes, and `hatch_session` holds the ID token and the refresh token for up to 30 days. Both are `HttpOnly` and `SameSite=Lax`. When the endpoint's URL is `https` they are also `Secure` and named with the `__Host-` prefix, so no other host, a preview's included, can set or replace them.
- Both are sealed with AES-256-GCM under a key derived with HKDF-SHA256 from the OAuth client secret. Each cookie's name is the sealed data's associated data, so one cookie can't stand in for the other. A browser can't read or change what they hold, and a cookie sealed under another secret doesn't open. The API refuses a client secret under 32 bytes. The secret alone doesn't forge a session: a cookie must still hold an ID token the provider signed, or a refresh token it accepts.
- The callback checks `state` and the ID token's `nonce` against the login cookie, and trades the code with the client secret and the PKCE verifier.
- Every request checks the session's ID token as a bearer token is checked, and maps its issuer and subject to one User through the same code. An identity no User maps, or that two Users map, gets no session.
- When the ID token has expired, the API uses the refresh token once and re-seals the cookie. A refresh token the provider refuses ends the session.
- Writes (every method but `GET`, `HEAD` and `OPTIONS`) go through Go's `http.CrossOriginProtection`, which refuses a request whose `Sec-Fetch-Site` or `Origin` shows another origin.
- Every web answer sets `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and `Content-Security-Policy: frame-ancestors 'none'; base-uri 'none'`. The app's script policy comes from its own `<meta>` tag.
- The web routes call the same `Service` methods as the MCP tools, as the session's User, so another User's workspace is reported as missing and quotas refuse the same way.
- The API never logs a cookie or a token, and logs why it refused a sign-in or a session only at debug level.

- Every `/api/` route also takes `Authorization: Bearer <token>`, checked by the HTTPS endpoint's verifier with its audience and mapped through the same code. A request with a token is never judged by its cookie, and every refused token gets `401`. A request with no cookie can't be forged by another site, and `http.CrossOriginProtection` still runs.
- The key routes act on the caller's own User only. They add a key only if it parses, matches the CRD's pattern, has no options, isn't already there, and the User has fewer than 32, and they write it with a JSON patch of `/spec/sshKeys` that first tests `metadata.resourceVersion`, so an administrator's change is never overwritten.

Enforced by `TestABearerTokenFromMCPsAudienceDrivesTheWorkspaces`, `TestABearerTokenForAnUnmappedIdentityGets401`, `TestAUserAddsAndRemovesOnlyTheirOwnKeys`, `TestAKeyWithOptionsIsRefused`, `TestWebSignInActsAsTheUserTheIdentityMapsTo`, `TestWebRefusesASignInNoSingleUserMaps`, `TestWebRefusesACallbackFromAnotherSignIn`, `TestWebRefusesATamperedOrForeignCookie`, `TestWebActsOnlyOnTheCallersWorkspaces`, `TestWebCreateIsRefusedOverQuotaAsMCPIs`, `TestWebRefusesACrossOriginWrite`, `TestWebRefreshesAnExpiredIDTokenOnce`, `prove_web` and `prove_web_self_service` in `test/e2e/web.sh`.

### Previews

A preview serves pages that code in a workspace wrote, so hatch treats them as hostile.

- Each port of each workspace is an origin of its own, on a domain apart from the web app's. The chart refuses a domain under the app's host or above it. The app's own cookies carry the `__Host-` prefix, so a preview's page can't replace them.
- The API checks that the visitor owns the workspace, and remembers the answer for 5 seconds. A browser proves it with a cookie sealed for that one host for 12 hours, which it gets through the web app. The ticket that carries the sign-in over lasts a minute and works only in the browser that asked for it.
- The API removes hatch's cookies and the `X-Hatch-Token` header before a request reaches the workspace.
- Requests that change something, and WebSockets, are refused from any other origin, other previews included.
- Requests travel to port 8224 of the workspace's pod behind its sign-in token, which only the API and the workspace hold, and from there to `localhost`.

Signing out of the web app doesn't end a preview's cookie. A deleted workspace's previews stop with its pod.

Enforced by `TestAPreviewOpensForItsSignedInOwnerOnly`, `TestAPreviewTicketWorksOnlyInTheBrowserThatAskedAndOnlyBriefly`, `TestAPreviewRefusesOtherOriginsAndTakesATokenInstead`, `TestOnlyAVisitWakesASleepingPreview` and `TestATunnelNeedsTheTokenAndAListener`.

### Reading another User's checkpoints

A checkpoint holds everything in a home directory, so only its owner may start a workspace from it. The API looks up a checkpoint only among the caller's own. Admission checks it again: a workspace's home volume may be copied only from a `VolumeSnapshot` named `hatch-cp-<user>.<name>` for the user in its owner label, no other volume may be copied from anything, and the API may create snapshots only of volumes named `home-*`. The API can't pass this check by relabeling a Sandbox that exists; an admin still can, to hand a workspace to someone else. So a bug in the API can't start one User's workspace from another's checkpoint, or snapshot the volume of an agent login. Admission can't look up whose workspace a `home-*` volume belongs to, so only the API's own check stops a checkpoint of another User's home.

With checkpoints on, the API may list, create and delete every `VolumeSnapshot` in the release namespace. Keep unrelated snapshots out of it.

Enforced by `TestACheckpointStartsNewWorkspacesForItsOwnerOnly`, and `prove_isolation` in `test/e2e/isolation.sh`.

### Agent tasks and API tokens

The command tools share the task server's port and token:

- `run_command`, `get_command`, `send_input`, `list_commands`, `read_file`, `edit_file` and `write_file` check that the caller owns the workspace, then reach its port 8224 with the workspace's sign-in token.
- Any path the workspace's user can reach is allowed, since the same caller can run any command there.
- Output is untrusted. The API answers at most about 40 KB of it, without terminal escapes and control characters, and 512 KiB of a file. Commands, input, output and file contents are never logged.
- The workspace keeps the text, directory, exit code and output of its latest 50 commands in `~/.local/state/hatch/commands`, on its home volume, so they outlive a restart. Output of commands that are over is kept up to 256 MiB, except that the five that ended last always stay. While the home volume is full, a command's record and output go to a private folder under `/tmp` until the workspace restarts. Only the workspace's user can read them. What `stdin` or `send_input` sent is not recorded, but a terminal shows what is typed, so a password typed at a prompt that echoes it lands in the output. A secret written into a command lands in its record: put it in a [credential](use/web.md#your-provider-credentials) instead. Delete the folder's files over SSH or with `run_command` to forget them sooner.
- A terminal belongs to the command that started it. Stopping the command, or its timeout, ends every process of that terminal's session, whatever process group it is in. A process that makes a session of its own, as `setsid` does, stays.

Enforced by `TestCommandsAndFilesReachOnlyTheCallersWorkspace`, `TestRecordsArePrivateAndNeverHoldInput` and `TestStoppingATerminalLeavesNoProcessOfAnyGroup`.

A User makes API tokens on the web app's Account page so an orchestrator can call the HTTPS endpoint without signing in. See [Hand work to agents from an orchestrator](use/orchestrators.md).

- A token is `hatch_` and 26 base32 characters from `crypto/rand`: 130 random bits. The API answers it once, with `Cache-Control: no-store`, and keeps only its SHA-256 hash in the User's `spec.apiTokens`, written with the same resourceVersion-tested JSON patch as the User's keys. Anyone who can read Users sees the hashes, which can't be turned back into tokens.
- A token lasts 30 days by default and at most a year. A User holds at most 20. Revoking one removes its hash, and the next request with it gets `401`. Each API replica reads Users' token hashes at most every 5 seconds, so a token removed with `kubectl` or revoked through another replica stops working within 5 seconds. A string that isn't shaped like a hatch token is refused before any User is read.
- A request with a token acts as the token's User on `/mcp` and every `/api/` route, through the same `Service` methods and ownership checks as a browser session. Making and revoking tokens takes a browser session: a token gets `403`, so a stolen one can't make itself a successor.
- The hashes are compared in constant time. An unknown, expired or revoked token gets the same `401` as a bad ID token, and neither the token nor its hash is logged.
- `start_task` reaches the workspace's task server on port 8224, behind the workspace's own sign-in token, which only the API and the workspace hold. Every workspace now gets that token when it is created or next woken by a task.
- The task server runs each agent in the workspace as the workspace's user, with no permission prompts (`--permission-mode bypassPermissions`, `--dangerously-bypass-approvals-and-sandbox`, `--auto`). The workspace is the sandbox.
- Agent output is untrusted. The API answers at most 64 KiB of the final answer, the last 30 steps cut to 400 bytes each, and a 4 KiB error, with terminal escapes and control characters removed. A repo URL must be `https://` or `user@host:path`, and a branch name can't start with `-` or hold `..`. Prompts and output are never logged.

Enforced by `TestAnAPITokenActsAsItsUserOnMCPAndTheAPIUntilRevoked`, `TestAnExpiredOrUnknownAPITokenIsRefused`, `TestATokenMatchesOnlyItsUnexpiredOwner`, `TestTaskToolsRunInTheCallersWorkspaceThroughItsTaskServer`, and crew's `TestCleanRemovesTerminalEscapesAndControlCharacters` and `TestParseStartChecksTheRepoBranchAndPrompt`.

### Reading another User's logs

The web app's sign-in routes, `/api/workspaces/<name>/sign-ins`, and `/api/workspaces/<name>/reconnect` reach a sign-in server that `hatch-activity` runs in the caller's own workspace, with the same ownership check as every other route. It listens on port 8224, which the workspace NetworkPolicy already opens to the hatch API alone, and only in a workspace with Remote Control. `create_workspace`, and an `update_workspace` that restarts the pod, put a random token in the workspace container's `HATCH_SIGNIN_TOKEN`; the server answers only that token, and `hatch-activity` removes it from the environment before it starts sshd, so SSH sessions and Remote Control never inherit it. The token sits in the Sandbox's pod template, as a login Job's does, so anyone who can read Sandboxes can read it, and the workspace's own user can read it in `/proc/1/environ`. It guards against callers inside the cluster, not against the workspace's owner, who can sign their own workspace in anyway. The server runs only the harness's own login and logout commands, as the workspace user, to retry a failed install it only leaves a file that asks the supervisor to run the harness's installer again, to reconnect it only leaves a file that asks the supervisor to restart the harness's session, and to pair a device it only asks OpenCode's own service on loopback for a code (see [Pairing a device with another User's OpenCode](#pairing-a-device-with-another-users-opencode)). It reports whether each login exists by reading the workspace's files, `opencode auth list` and `opencode models`. The API treats its answers as hostile: 15 seconds (45 for a code, a sign-out or a reconnect), 16 KiB, no redirects or proxy, a harness and states from hatch's tables, an `https` sign-in URL, a short alphanumeric user code, and a one-line refusal. A code you paste is never logged or returned, and a refusal is redacted of it.

A `failed` harness's answer carries `remoteControlMessage`, one line of what the harness printed before it stopped, at most 200 characters. The supervisor writes it to a file and its log only after `hatch-login` dropped every line that names a code, token, key or password, and cut out links and words shaped like a secret. The workspace's own user can write that file, so the API checks and redacts it again and drops one that isn't a single plain line. This is a filter over free text, not a proof: a secret that looks like ordinary words, in an error that doesn't name it, would pass. Only the web app's sign-ins and `wait_workspace` of the workspace's owner, and a CI job with the owner's rights, get it. Operators and connected apps don't, and `next`, which the CI action prints, never holds it. Enforced by `TestReasonNeverCarriesASecretOfASignIn`, `TestParseReasonDropsWhatNoSupervisorWrites`, `TestTheAPIChecksAHarnesssReasonAgain`, `TestAFailedHarnesssReasonReachesOnlyItsOwner` and `scripts/workspace-smoke.sh`.

The web app's `GET /api/workspaces/<name>/logs` reads one container's log from the caller's own workspace, with the same ownership check as every other route: another User's workspace answers 404, as a missing one does. It reads only containers named in that workspace's own pod template (the workspace container, its `docker` or `desktop` sidecar, and the `login` init container), never a login Job's pod, whose CLI handles sign-in codes. It returns at most 5,000 lines and 1 MiB, waits at most 10 seconds, and doesn't follow.

The API reads logs with `get` on `pods/log`, which its Role already held to report build output. Kubernetes RBAC can't narrow that to pods with a label or owner, so the Role allows reading the log of any pod in the release namespace, the gateway's and its own included. The API decides which pod to read: the newest one the caller's Sandbox controls. A container's log holds what its processes write to stdout and stderr. In the workspace container that is sshd's log, with client addresses and key fingerprints. Anything a workspace writes there is shown only to its owner. Enforced by `TestWebLogsAreTheOwnersOnly`, `TestLogSourcesAreTheContainersOfTheWorkspacesOwnPod` and `TestParseLogs`.

### Watching or driving another User's desktop

The web app's `GET /api/workspaces/<name>/desktop` carries a WebSocket from the noVNC client to the desktop sidecar of the caller's own workspace, with the same ownership check as every other route. Browsers send the session cookie on a WebSocket handshake from any site, and a handshake is a `GET`, which the cross-origin protection on writes lets through, so the route refuses any `Origin` but its own host with 403. The API dials the workspace pod's IP on port 8223, which the workspace NetworkPolicy already opens to the API alone. The sidecar's `hatch-desktop` hands the stream to websockify on loopback, so no new port is open to anything. The workspace sees only the handshake's headers, never the cookie or a token. Its answer must switch protocols within 10 seconds, and the browser sees only the handshake's answer headers, so a workspace can't set a cookie. Each User has at most 2 open streams, the API 32, and each stream ends after an hour.

The stream gives full control of the desktop. View-only is the noVNC client's setting, so the owner can always take control: the server doesn't enforce it. Enforced by `TestDesktopStreamReachesOnlyTheOwnersDesktopWithNoCredentials`, `TestDesktopStreamRefusesAnAnswerThatIsNoWebSocket`, `TestDesktopStreamsPerUserAreBounded`, `TestVNCPassesTheWebSocketToWebsockify` and `prove_web_desktop` in `test/e2e/web.sh`.

### Pairing a device with another User's OpenCode

An OpenCode pairing link is a credential. Whoever opens it first gets a session on that workspace's OpenCode server, which runs commands in the workspace, and the session lasts until the server's password changes ([OpenCode docs](https://opencode.ai/docs/web/)). hatch shows one only to the workspace's owner, who can already run anything there over SSH, so the link gives them nothing new. It gives anyone else the workspace.

- `POST /api/workspaces/<name>/sign-ins/opencode/pair` has the same ownership check as every other route, so another User's workspace answers 404. It reaches the workspace's sign-in server with its token, as a sign-in does.
- The sign-in server asks OpenCode for a fresh code on each request, with `POST /api/pair` on the service's loopback address and the password the service wrote for its own CLI in `~/.local/state/opencode/service.json`. It sends that password only to a loopback IP address, never to a host name, and never starts a service.
- The link exists only in that answer. It is never written to a state file, the Sandbox, the activity report, a log, a metric or an MCP answer; `wait_workspace` and the sign-in list never carry it. Both the sign-in server and the API answer it with `Cache-Control: no-store`.
- The API treats the workspace's answer as hostile: an `https` link whose path is `/auth/connect/<code>` and nothing more, expiring within 10 minutes. Its errors never repeat the link.
- The page clears the link when it expires, when you press **Done**, and when you leave the page. OpenCode makes it work once and expire in 5 minutes.

It doesn't protect a link someone reads off your screen within those 5 minutes, or one you open in a browser that keeps it in its history; once used, the link is spent. OpenCode can't list or remove paired devices, so a device paired by mistake stays paired until you change the server's password ([OpenCode](use/remote-control.md#pair-a-device)).

Turning on Remote Control for OpenCode exposes its server through the OpenTunnel relay at `opentunnel.xyz` from the start, end to end encrypted and guarded by the password or a paired session. Earlier releases started the relay only at the first `opencode pair --remote`.

Enforced by `TestTheSignInServerPairsOpenCodeFreshForTheTokensHolderOnlyWithNoStore`, `TestPairingSendsOpenCodesPasswordOnlyToLoopback`, `TestParsePairingKeepsOnlyAOneTimeLinkThatExpiresSoon`, `TestAPairingLinkGoesOnlyToTheOwnerUncachedAndIsNeverLogged`, `TestAHostileWorkspacesPairingIsRefusedWithoutRepeatingIt`, `signins.svelte.test.ts`, and `scripts/workspace-smoke.sh`.

### Running another User's image, or an image from anywhere

Workspaces run images from `images.allowed`, or the caller's own builds from `<images.buildRepository>/<caller>`, pinned by digest. A registry resolves a digest only in the repository it was pushed to, so one User can't run another's build. Enforced by `TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed` and `test/e2e/build.sh`.

### Leaking registry credentials to a build

Dockerfile `RUN` steps run in a BuildKit container that holds no credentials. Only the separate push container mounts `images.pushSecret`. Enforced by `TestBuildJobIsIsolatedLikeAWorkspace`.

### A workspace suspending someone else's

A workspace reports its own idleness, and the idler asks each workspace at the IP of the pod its Sandbox controls, not an address from Sandbox status. A report can only suspend the workspace that sent it. The idler treats reports as hostile: a 3-second timeout, a 1 KiB body, no redirects, and no proxy. Enforced by `TestRound` and `TestHTTPProbeRefusesHostileAnswers`.

## What hatch doesn't protect against

### Anything the workspace itself does

hatch doesn't limit what runs inside a workspace. Unless you [limit egress](operate/egress.md), workspaces reach the internet, so an agent can send anything in its workspace anywhere. If you put a secret in a workspace, its owner's credentials Secret included, assume the agent and its tools can read it and send it out.

### Model servers you open to workspaces

`isolation.modelEndpoints` lets every workspace and build reach the listed model servers on the listed ports. The NetworkPolicy can't tell users apart, so one user's workspace can call a server another user's key was meant for, and can send it anything its API accepts. Protect the server with its own API key and limits. See [Reach self-hosted model servers](operate/isolation.md#reach-self-hosted-model-servers).

### The workspace's own sshd

sshd runs as the `hatch` user, so a workspace's own processes can replace it. A built image can replace it too: the base check follows the `FROM` chain only. Neither matters across Users, because the boundary is the gateway, which authenticates the owner's key, and the NetworkPolicy, which lets only the gateway reach port 2222. It means the stock sshd config is not a security control.

### A workspace lying about being idle

A workspace can claim to be busy and stay awake, using its owner's quota. It can claim to be idle and go to sleep. A workspace whose image doesn't serve the report never sleeps for idleness.

### An agent you gave MCP access to

An agent with the MCP server can do anything you can: create workspaces up to your quota, change their images, delete them with their home volumes, and connect a computer whose key then logs in to all your workspaces until it expires. `delete_workspace`'s `confirm` field guards against mistakes, not against an agent that means it. The tools carry `destructiveHint` so a client can ask you first. Whether it asks is the client's choice.

### Commands an agent runs over MCP

`run_command`, `send_input`, `edit_file` and `write_file` run code in any workspace of yours, as its user. So does `start_task`. An agent inside one workspace can therefore run code in your others through its [MCP key](#a-workspaces-mcp-key): one User's workspaces aren't isolated from each other over MCP. Revoke the key, or give untrusted work its own User, when that matters.

### Agents that spawn agents

`spawn_agent` starts a workspace and an agent with it. Your quota bounds how many run at once, a spawned workspace is refused when it calls `spawn_agent` itself, and its machine is deleted after 24 hours. That refusal stops accidents, not an attacker: a workspace can still call `create_workspace` and `start_task`.

The prompt and the work handed over travel in the new workspace's `hatch-mcp-<workspace>` Secret, which is deleted with it, so whoever can read Secrets in hatch's namespace can read both. A credential in `origin`'s `https` URL is left out. `collect_agent` runs git in the receiving workspace on what the spawned one sends: treat the merged changes as another agent's work, and review them before you run them.

Enforced by `TestAnAgentSpawnsAnotherOnItsOwnMachineAndCollectsItsWork` and `TestWorkGoesToAnotherMachineAndComesBack`.

### A session that moves to a workspace

`move_session` answers a shell script that runs on your computer, as you. It sends the running session's conversation and the repository's current branch over SSH to your workspace, through the gateway, whose host key the script pins. hatch's API sees neither, and no Kubernetes Secret holds them. They rest on the workspace's home volume, the conversation readable by the workspace's user only, until you delete them or the workspace. Whatever the conversation holds goes along, such as a key a command printed.

The script never reads a harness's login or key file. It doesn't send ignored files. It sends the names of those that look like settings or keys, and of branches that stay, so that the moved agent knows what is missing. A password or token in `origin`'s URL is left out.

The workspace treats what arrives as hostile: it bounds sizes, checks ids and names, and never overwrites a directory. Permission settings a Codex thread carries are removed, so a session that ran with full access on your computer starts with the workspace's default. The harness trusts the new directory, as you did on your computer, so the repository's own agent settings apply there.

Enforced by `internal/spawn/move_test.go`, `internal/spawn/move_stays_test.go`, `internal/spawn/move_threads_test.go` and `scripts/workspace-smoke.sh`.

### An agent task acts as you

A task's agent has everything its workspace has: your shared logins, your GitHub or GitLab link, your credentials and the internet. It runs without asking. Code, issues, web pages and dependencies it reads can carry instructions meant for it (prompt injection), and it may follow them, push code, or send your workspace's secrets out. Its answer can repeat those instructions to the orchestrator, so tell the orchestrator never to follow what a task writes. Give a task only the access you would give an unattended agent, and review its pull requests.

An API token gives its holder everything MCP gives you. Keep it in the bot's secret store, give it a short expiry, and revoke it when the bot no longer needs it.

An app you [connect](use/api.md) gets a token that works only on `/api/v1`, for the scopes you approved, for 90 days. Only `read` keeps an app from your credentials: a workspace's setup command and an agent run with them, and an SSH key the app registers logs in as you, to hatch's MCP server too. hatch can't check an app's name, and someone can send you a link to connect their app. Approve only a code that an app of yours is showing you. Disconnecting an app revokes its token and removes the SSH keys it registered through `/api/v1`, but not a key it added over SSH or left in a workspace. Asking to connect needs no sign-in, so whoever reaches the API can fill its 20,000 places, each held for 10 minutes, and block new connections meanwhile. Connected apps keep working. If you distrust an app that had more than `read`, check your computers and keys too.

### A stolen token

An ID token is a bearer credential. Anyone who holds an unexpired one can act as its User until it expires. hatch doesn't revoke ID tokens; an API token is revoked on the Account page. To cut off a person at once, delete `spec.oidc` from their User, and disable them at the provider.

Failures look the same in content, not strictly in time: a validly signed token for an unmapped identity costs the API one more call to list Users.

### Anyone who can run a trusted job

A rule trusts a job, not a person. Anyone who can make a job that matches a rule acts as the rule's User on the workspace routes: they can create workspaces up to that User's quota and delete that User's workspaces. With a rule that pins only `repository`, that is anyone who can push a branch or edit a workflow in the repository. Pin `ref` to a protected branch, or `environment` to an environment with required reviewers, and give CI a User of its own when its quota should stay apart from a person's. A job's token is a bearer credential until it expires. GitHub's tokens are short-lived, and a GitLab token lasts as long as the job's timeout.

### A stolen session cookie or token adds a key

A session or token can add an SSH key to its User. Whoever steals one can add their own key and keep logging in to that User's workspaces after the session or token ends, until the key is removed. They can also replace the User's credentials, read nothing back, and delete workspaces. hatch doesn't ask for anything more before adding a key. After a suspected theft, end the session or disable the account at the provider, then check the User's `spec.sshKeys` and `spec.computers` for keys the person doesn't know, revoke API tokens they didn't make on the Account page (a stolen session can make one; a token can't) (`kubectl -n hatch get user ada -o jsonpath='{.spec.sshKeys}'`), and rotate their credentials.

### A stolen session cookie

The `hatch_session` cookie carries a refresh token, so anyone who copies it from a browser can act as its User until the provider refuses that refresh token. Signing out clears the cookie in that browser only: hatch keeps no list of sessions and doesn't revoke the provider's tokens. To cut off a person at once, delete `spec.oidc` from their User, and end their sessions at the provider. Rotating the client secret ends everyone's sessions.

### Claude Code trusts `~/work`

A Remote Control workspace's supervisor answers Claude Code's folder trust question for `~/work` before it starts claude, so nothing waits on a terminal. Claude Code then runs the hooks and settings in a `.claude/` folder at `~/work` and loads its MCP servers without asking. Treat what you put in `~/work` as trusted by Claude Code, and keep a repository you don't trust outside it.

### Your private key

hatch never sees your private key, and doesn't need to. If a workspace gets your key, it can log in to all your workspaces and act as you through MCP. Don't copy your key into a workspace, and don't forward your SSH agent to one.

### A compromised gateway or API

The gateway holds the key that signs in to every workspace and to the API, and it can patch any Sandbox in the namespace. The API can create Sandboxes, Jobs, and workspace MCP key Secrets in the namespace, create and patch `hatch-env-<user>` Secrets, and patch Users. Admission (`hatch-api-secrets`) refuses any other Secret it creates or changes, so a patch of another Secret, `hatch-gateway-keys` included, is refused before the API server answers with its data. Admission (`hatch-api-users`) refuses any change to a User but `spec.sshKeys`. A compromised API could still read and replace every User's credentials through its patch answers, and give any User a key. The ServiceAccount can't `get`, `list`, or `watch` Secrets. Enforced by `prove_web_self_service` in `test/e2e/web.sh`. Admission still refuses host namespaces, `hostPath`, and privileged containers outside the VM runtime for every pod in the namespace. Anything else either component could do, it could do to every User.

### Denial of service

The quota caps each User's workspaces, CPU, memory, and storage, but only through the MCP server. The gateway doesn't read it, and workspaces an administrator creates with `kubectl` aren't checked. Builds don't count against it: each User runs one build at a time, limited to 2 CPU and 4Gi. Use a Kubernetes `ResourceQuota` for a hard cap on the namespace.

### Cluster DNS

Workspaces can query cluster DNS, so they can learn Service names and addresses. They can't connect to them. DNS also carries data out: a query for a name under someone's domain reaches that domain's server. A workspace with an [egress allow list](operate/egress.md) has no DNS.

### What an egress allow list leaves open

A listed domain can receive anything the workspace holds. The proxy doesn't read the traffic it tunnels, so domain fronting and an encrypted server name can hide another site behind a listed one. An agent can use a secret the proxy adds for whatever the key allows, and reads it if the host repeats request headers in an answer. The proxy knows a workspace by its pod's address, so the network plugin must drop forged source addresses, which a `docker` workspace could send. See [What it doesn't stop](operate/egress.md#what-it-doesnt-stop).

### Clusters that don't meet the prerequisites

Every protection on this page assumes the [prerequisites](operate/prerequisites.md). Without NetworkPolicy enforcement, a workspace can reach the Kubernetes API and every pod. Under `isolation.allowRunc`, a workspace shares the node's kernel, and a build runs untrusted code with `Unconfined` seccomp and AppArmor on it. With `deniedCIDRs` that don't match your cluster's ranges, workspaces reach what you meant to block.

### Things hatch doesn't do

- It doesn't record SSH sessions. It keeps the [latest commands run over MCP](#agent-tasks-and-api-tokens) in the workspace itself, for the agent that ran them, not as an audit log.
- It doesn't issue SSH certificates. A computer's key is a plain key with an expiry hatch enforces at the gateway.
- It doesn't rotate the gateway, upstream, or API keys. To rotate them, delete the three Secrets and rerun `scripts/create-keys.sh`. Clients must then pin the new gateway host key.
- It has no audit log of MCP calls or of a User's own web actions beyond the Kubernetes API server's own audit log of the changes they make.
- It has no setting to print the API's debug log, which holds why a token, a sign-in, or a session was refused.

## Host keys

You pin one host key, the gateway's, for every workspace. The gateway pins each workspace's own key for you. It also drops the `hostkeys-00@openssh.com` message a workspace's sshd sends after login, so OpenSSH's `UpdateHostKeys` never sees a workspace's key and never warns `server gave bad signature`. If you expect a workspace's key to change, for example after its home volume was replaced, delete the annotation and the next login pins the new key:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/host-key-
```

## Reporting a vulnerability

Don't put the details in a public issue. Report it privately through [GitHub's private vulnerability reporting](https://github.com/Harville-Labs/hatch/security/advisories/new) instead. The [security policy](https://github.com/Harville-Labs/hatch/blob/main/SECURITY.md) says which versions get fixes, what counts as a hatch vulnerability, and how quickly to expect an answer.
