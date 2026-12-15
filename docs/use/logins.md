# Shared logins

When your operator turns on `logins`, you log in to Claude Code once and every workspace you own uses that login. Without it, each workspace needs its own login. GitHub and GitLab links are shared the same way; see [GitHub and GitLab](github-gitlab.md).

| Step | Status |
|---|---|
| Every workspace you own binds `~/.claude/.credentials.json` from your login volume, `hatch-login-<you>` | Tested by unit tests (`TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume`). `prove_logins` in `test/e2e/logins.sh` checks it on kind but hasn't passed yet |
| A file written in one workspace is read in another | Checked by `prove_logins`, with a `hostPath` volume standing in for a ReadWriteMany one, which hasn't passed yet |
| A workspace's own login moves to the shared file when that file is empty | Tested by `TestTheLoginInitCreatesTheFilesAndMovesAnExistingLoginToTheVolume` |
| Claude Code refreshes one login from many workspaces at once | Tried by hand on a cluster with a claude.ai login and a Longhorn ReadWriteMany volume over NFS: 46 of 46 concurrent `claude -p` runs across two pods on two nodes succeeded from an expired token, and the refresh token rotated each round. Those pods mounted the file the way hatch does, but hatch didn't create them. Not in CI. |
| The web app's Account page and `/api/logins` start a login pod, show its sign-in URL, pass on the code, and record the outcome | Tested by unit tests against a stand-in login pod (`TestABrowserLogsInThroughALoginPodAndTheCodeIsNeverLoggedOrReturned`, `TestLogoutEmptiesTheLoginWithALogoutPod`). Not run on a cluster: the e2e test doesn't start a login pod |
| `hatch-login` in the workspace image scrapes the sign-in URL, passes on a code, and logs out by emptying the file in place | Tested by `internal/login` unit tests and `scripts/workspace-smoke.sh` with a stand-in `claude`. The real `claude auth login` printing its URL without a terminal and refusing a malformed code was seen by hand, not in CI |

## How it works

Claude Code keeps its browser login in `~/.claude/.credentials.json` and replaces the refresh token each time it refreshes. A copy of the file in each workspace would break: the first workspace to refresh spends the refresh token, and the others are logged out.

So there is one file. Each of your workspaces mounts it from your volume at `~/.claude/.credentials.json`, and a refresh in any workspace is what every other workspace reads next. Claude Code reads the file again before it refreshes, so a long-running session follows the shared login too.

Before your workspace starts, a short init container creates `~/.claude` and an empty login file if they're missing. An empty file reads as logged out. If the shared file is empty and the workspace already has its own login, that login becomes the shared one.

## Log in

### From the web app

Open the web app's **Account** page and link Claude Code under **Agent logins**. hatch starts a short-lived login pod for you, and once that pod has installed Claude Code, the web app shows a sign-in link. Open the link, approve the login on claude.ai, and paste the code the page shows back into the web app. Every workspace you own is then logged in, including ones you create later.

**Sign out** empties the shared login file, so every workspace reads as logged out. hatch hasn't tested what a Claude Code session that is already running does then.

The section shows only when your operator turns on `logins`.

### From a script

The same steps are API routes. Each takes a bearer token from the issuer your MCP-over-HTTPS client uses, as every `/api/` route does ([the web app](web.md)), and acts only on your own login:

```sh
api=https://hatch.example.com
auth="Authorization: Bearer $TOKEN"
curl -fsS -X POST -H "$auth" "$api/api/logins/claude"     # start: {"harness":"claude","state":"pending",...}
curl -fsS -H "$auth" "$api/api/logins"                     # repeat until the login has a "url"
# open the url, approve, and copy the code
curl -fsS -X POST -H "$auth" -H 'Content-Type: application/json' \
  -d '{"code":"<the code>"}' "$api/api/logins/claude/code"   # {"state":"loggedIn",...}
curl -fsS -X DELETE -H "$auth" "$api/api/logins/claude"   # log out: {"state":"none",...}
```

| Route | Answer |
|---|---|
| `GET /api/logins` | Each login with its `state`: `none`, `pending`, `loggedIn` or `failed`, `url` while pending, and `updatedAt`. 404 when logins are off. |
| `POST /api/logins/claude` | 201 with a `pending` login. While one is pending, the same one. |
| `POST /api/logins/claude/code` | Body `{"code": "..."}`, at most 4 KiB. 200 when logged in; 400 with Claude Code's own message when it refused the code. A code it thinks is cut short keeps the login pending, so you can paste it again. |
| `DELETE /api/logins/claude` | Empties the login file. 200 with state `none`. |

`loggedIn` and `failed` are what the last login or logout through hatch ended in. hatch doesn't read the file, so a login made over `ssh`, or one a failed refresh emptied, doesn't change them.

### From a workspace

You can also log in by hand from any one of your workspaces:

```sh
ssh dev
claude auth login
```

## How a browser login works

The login pod runs the workspace image with the same isolation as a workspace: the VM runtime, no Kubernetes credentials, and the workspace network policy, which admits only the hatch API on port 8224. It mounts only your login file, bound from `hatch-login-<you>` the same way your workspaces bind it, and runs `hatch-login`. That installs Claude Code with its official installer, runs `claude auth login`, and serves the sign-in link and the CLI's answers to the API, which sends a token only the pod's Job holds. Claude Code writes the login into the shared file itself; hatch never calls Anthropic's sign-in endpoints.

The code you paste passes through the API to the CLI's input. It is never logged or sent back, even in an error. The pod stops after 15 minutes, or once the login ends, and the API records the outcome as an annotation on your login volume claim.

A logout runs the same pod with `hatch-login --logout`, which empties the file in place. Removing or replacing the file would leave your running workspaces bound to the old one.

## Workspaces you already have

A workspace made before your operator turned `logins` on gets the shared login after an `update_workspace` call that changes anything, such as its `ttl`, the next time it starts. Put it to sleep and wake it to start it now. If the shared file is still empty then, the workspace's own login becomes the shared one.

A workspace requested from a warm pool keeps its own login.

## When a refresh fails

If Claude Code can't refresh the login, it rewrites the file without a refresh token, and every workspace is logged out at once. Sign in again from the web app, or run `claude auth login` in one of them. This was seen by hand, not in CI.

## Which logins are shared

The web app's `GET /api/session` gives each [Remote Control](remote-control.md) harness a `shareable` flag in `options.remoteControlHarnesses`. Only a harness whose login file hatch shares is `true`.

| Harness | `shareable` | Why |
|---|---|---|
| `claude` | `true` | Its login file is shared, as above |
| `codex` | `false` | OpenAI's docs say not to share `~/.codex/auth.json` between machines that run at once |
| `t3` | `false` | Each workspace is its own T3 environment, with its own credential and key pair under `~/.t3/userdata/secrets` |
| `opencode` | `false` | It has no login file: it uses provider keys or `opencode providers` logins |

## What isn't shared

- **Codex.** Its login in `~/.codex/auth.json` stays in each workspace. OpenAI's docs say not to share that file between machines that run at once, and hatch hasn't tested it.
- **Settings and history.** Only the login file is shared. The rest of `~/.claude`, such as settings, trusted folders and sessions, stays in each workspace.
- **API keys and tokens.** `ANTHROPIC_API_KEY` and `CLAUDE_CODE_OAUTH_TOKEN` come from [your credentials](harnesses/index.md#provider-credentials), not from this file.
