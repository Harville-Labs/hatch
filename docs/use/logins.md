# Shared logins

When your operator turns on `logins`, you log in to Claude Code once and every workspace you own uses that login. Without it, each workspace needs its own login.

| Step | Status |
|---|---|
| Every workspace you own binds `~/.claude/.credentials.json` from your login volume, `hatch-login-<you>` | Tested by unit tests (`TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume`). `prove_logins` in `test/e2e/logins.sh` checks it on kind but hasn't passed yet |
| A file written in one workspace is read in another | Checked by `prove_logins`, with a `hostPath` volume standing in for a ReadWriteMany one, which hasn't passed yet |
| A workspace's own login moves to the shared file when that file is empty | Tested by `TestTheLoginInitCreatesTheFilesAndMovesAnExistingLoginToTheVolume` |
| Claude Code refreshes one login from many workspaces at once | Tried by hand on a cluster with a claude.ai login and a Longhorn ReadWriteMany volume over NFS: 46 of 46 concurrent `claude -p` runs across two pods on two nodes succeeded from an expired token, and the refresh token rotated each round. Those pods mounted the file the way hatch does, but hatch didn't create them. Not in CI. |

## How it works

Claude Code keeps its browser login in `~/.claude/.credentials.json` and replaces the refresh token each time it refreshes. A copy of the file in each workspace would break: the first workspace to refresh spends the refresh token, and the others are logged out.

So there is one file. Each of your workspaces mounts it from your volume at `~/.claude/.credentials.json`, and a refresh in any workspace is what every other workspace reads next. Claude Code reads the file again before it refreshes, so a long-running session follows the shared login too.

Before your workspace starts, a short init container creates `~/.claude` and an empty login file if they're missing. An empty file reads as logged out. If the shared file is empty and the workspace already has its own login, that login becomes the shared one.

## Log in

Log in from any one of your workspaces:

```sh
ssh dev
claude auth login
```

Your other workspaces are logged in too, including ones you create later.

## Workspaces you already have

A workspace made before your operator turned `logins` on gets the shared login after an `update_workspace` call that changes anything, such as its `ttl`, the next time it starts. Put it to sleep and wake it to start it now. If the shared file is still empty then, the workspace's own login becomes the shared one.

A workspace requested from a warm pool keeps its own login.

## When a refresh fails

If Claude Code can't refresh the login, it rewrites the file without a refresh token, and every workspace is logged out at once. Run `claude auth login` again in one of them. This was seen by hand, not in CI.

## What isn't shared

- **Codex.** Its login in `~/.codex/auth.json` stays in each workspace. OpenAI's docs say not to share that file between machines that run at once, and hatch hasn't tested it.
- **Settings and history.** Only the login file is shared. The rest of `~/.claude`, such as settings, trusted folders and sessions, stays in each workspace.
- **API keys and tokens.** `ANTHROPIC_API_KEY` and `CLAUDE_CODE_OAUTH_TOKEN` come from [your credentials](harnesses/index.md#provider-credentials), not from this file.
