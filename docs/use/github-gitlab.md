# GitHub and GitLab

Link GitHub or GitLab once on the web app's **Account** page, and agents in every workspace you own use `gh`, `glab` and git over HTTPS as you. This is your own account signed in through each CLI's own sign-in. hatch registers no GitHub App and no OAuth app.

It needs your operator to turn on [`logins`](logins.md), which also shares your Claude Code login. Without it, sign in over SSH in each workspace with `gh auth login` or `glab auth login`.

| Step | Status |
|---|---|
| The workspace image has `gh` 2.107.0 and `glab` 1.139.0 for amd64 and arm64, each checked against a pinned sha256 | Built for arm64 by `docker buildx bake workspace` and run in `scripts/workspace-smoke.sh`. The amd64 build hasn't run outside CI |
| Every workspace binds `~/.config/gh` and `~/.config/glab-cli` from your login volume | Tested by `TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume`, and on kind by `prove_forge_links` in `test/e2e/logins.sh` |
| A link made in one workspace gives another a signed-in `gh`, git's credential helper and your commit identity | Checked on kind by `prove_forge_links`, with a stand-in token: a real account's sign-in can't run in CI |
| `hatch-login` shows the one-time code `gh auth login --web` prints, and the account once you approve it | Tested by `internal/login` unit tests and `scripts/workspace-smoke.sh` with a stand-in `gh` that prints what the real one prints. The real `gh auth login --web` printing its code headless was seen by hand in a container |
| A GitLab token is checked for its scopes, passed to `glab` on stdin, and never logged or returned | Tested by `internal/login` and `internal/api` unit tests and `scripts/workspace-smoke.sh` with a stand-in `glab`. Not tried with a real GitLab token |
| **Sign out** revokes the token and removes the link from every workspace, and is offered after a failed re-link too | Tested by `scripts/workspace-smoke.sh` with stand-ins. Not tried against GitHub or GitLab |

## Link GitHub

1. On the **Account** page, under **GitHub and GitLab**, leave **Host** empty for github.com, or enter your GitHub Enterprise Server's host.
2. Select **Link GitHub**. A short-lived login pod starts `gh auth login --web`, and within a few seconds the card shows a one-time code.
3. Copy the code, select **Open GitHub**, enter the code and authorize GitHub CLI.

The card changes to **linked as @you** by itself. The code is good for 15 minutes; after that, link again.

## Link GitLab

`glab` has a device sign-in, `glab auth login --device`, but its token lasts two hours and each refresh spends the refresh token. Two workspaces refreshing at once would sign each other out, so hatch can't share it. hatch links GitLab with a personal access token instead, which doesn't refresh.

1. Leave **Host** empty for gitlab.com, or enter your self-managed GitLab's host.
2. Select **Link GitLab**, then **Make a token**. GitLab's token page opens with the name `hatch` and the `api` and `write_repository` scopes filled in.
3. Pick an expiry and create the token. GitLab allows at most 365 days by default.
4. Paste the token into the card and select **Link**.

hatch checks the token with GitLab, refuses one without both scopes, and names the scope it lacks. When the token expires, link GitLab again.

## What agents get

| Forge | Scopes | What they allow |
|---|---|---|
| GitHub | `repo`, `read:org`, `gist`, `workflow` | Read and push every repository you can, private ones included; read your organizations and teams; read and write gists; change GitHub Actions workflows. `gh` always asks for the first three; hatch adds `workflow` so agents can push workflow files. |
| GitLab | `api`, `write_repository` | The whole GitLab API as you, in every group and project you can; pull and push over HTTPS. |

In every workspace you own:

- `gh` and `glab` are signed in as you.
- `git clone`, `pull` and `push` over `https://` to the linked host use the CLI as git's credential helper.
- Commits carry your name and email from the forge. If your GitHub email is private, it is your noreply address, `<id>+<user>@users.noreply.github.com`. GitLab's is your commit email, or `<id>-<user>@users.noreply.<host>`.

When both are linked, commits use the GitHub identity. A `git config --global user.email` of your own, or one in a repository, wins over either.

## Ask from an agent

The MCP tool `git_logins` tells an agent whether each forge is linked, as which account and on which host. It never shows a token or code and never starts a sign-in. When a forge isn't linked, it tells the agent to ask you to link it on the Account page.

## Re-link, sign out

- **Re-link** signs in again at the same host, for example after a GitLab token expired. To change the host, sign out first. A failed re-link may leave the earlier token working, so the card offers **Sign out** then too.
- **Sign out** runs `gh auth logout`, which revokes the GitHub CLI token, or revokes the GitLab token through GitLab's API, and removes the link and its git config from every workspace. If GitHub can't confirm the revoke, hatch removes the token from your volume anyway. Check that **GitHub CLI** is gone from your GitHub settings' **Applications** page.

A re-link doesn't revoke the token it replaces. Revoke old ones on GitHub's **Applications** page or GitLab's **Personal access tokens** page.

## How it works

`~/.config/gh` and `~/.config/glab-cli` are bound from your login volume, `hatch-login-<you>`, as `~/.claude/.credentials.json` is. A link runs in a login pod with the same isolation as a workspace: `hatch-login` runs `hatch-forge login`, which signs the CLI in with plain-text storage, since workspaces have no keyring. For GitHub it asks for a token that doesn't expire (`--expiring=false`), so no workspace refreshes it. It then writes `hatch.gitconfig` beside the CLI's config, with the credential helper and your identity. The image's `/etc/gitconfig` includes both forges' `hatch.gitconfig`, so every workspace picks up a link at once.

Link from the Account page, not with `glab auth login --web` or `--device` over SSH. Those sign in with a token that lasts two hours and refreshes, and since the directory is shared, two workspaces refreshing at once sign each other out. Run `glab auth login --stdin` with a personal access token instead, or `gh auth login --expiring=false`.

If a workspace had its own `~/.config/gh` or `~/.config/glab-cli` before your operator turned on logins, and the shared directory is empty, that workspace's config becomes the shared one at its next start. The Account page doesn't know about a login made that way, or over SSH.

A self-managed host on a private address is out of reach unless your operator narrows `isolation.deniedCIDRs.nodes`, which by default blocks `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`.

[Security](../security.md#your-github-and-gitlab-tokens) says who can read the token and how to revoke it.
