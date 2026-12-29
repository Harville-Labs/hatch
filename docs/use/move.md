# Move a running session to a workspace

You are working with an agent on your laptop and have to leave. Tell it:

> I'm about to leave, move this thread to another machine.

The agent moves the conversation and the repository it works in to a hatch workspace, where the work carries on. You open it from your phone.

The agent needs [hatch's MCP server](mcp.md) and an SSH key for hatch. If it has no key, it connects your computer first, as in [Connect your tools](connect.md).

## What happens

1. The agent calls `move_session`. hatch wakes the workspace you named, or makes a new one that stays until you delete it.
2. The agent runs the command `move_session` answers. It waits for the workspace, then sends the conversation and the git work over SSH.
3. The workspace resumes the conversation in the repository's new directory. Its first message says that it moved, and the agent there continues the work.
4. The command prints where to open the session, and the agent passes that on:

```text
Waiting for workspace move-k3v9q2.
Sending the conversation and the repository.
Moved: this conversation is now in workspace move-k3v9q2, in /home/hatch/work/app.
Not moved: branches with commits that are on no remote: spike/cache
Not moved, because git ignores them: .env, config/.env
Open it here: https://claude.ai/code/session_01ABC
```

The original on your laptop still exists. Don't continue in both, because each would go its own way.

The command prints `Moved` only when it sent the conversation as it is now. Run it again after a dropped connection, or to see the link again:

- If nothing changed on the laptop, it says that the conversation moved earlier, that nothing was sent now, and where to open it.
- If the laptop has newer work, it fails and says that the newer work wasn't sent. It never overwrites the workspace's copy, which may have gone on. To move the newer work, the agent calls `move_session` without `workspace`, which makes a new workspace.

Newer work is a different commit, branch or file in the repository, or more than one new message from you. One new message doesn't count, because it may be the one that asks for the link. The command says that what was said since isn't there.

If the harness isn't signed in on the workspace, the command says so. The conversation continues there by itself once you sign in.

| Input | Meaning |
|---|---|
| `harness` | Which harness the running session is, from the table below. |
| `directory` | The directory the session works in, as an absolute path on the computer. |
| `workspace` | Move to this workspace. It must run the harness's [Remote Control](remote-control.md), if the harness has one. |
| `name`, `size` | For a new workspace. |

## What moves

- The conversation. A Claude Code conversation that was compacted moves from its last compaction on.
- The repository's current branch with its whole history, unpushed commits and uncommitted changes. `git status` looks as it did, except that staged changes arrive unstaged.
- `origin`, without a password or token in its URL.

What stays:

- Files git ignores, such as `.env`, installed packages and build output. The command names those that look like settings or keys, and ignored git repositories. It doesn't name what is inside package folders such as `node_modules`.
- Other branches, tags and stashes. The command names the stashes, and the branches with commits that are on no remote.
- Changes in files you told git to skip, with `skip-worktree` or `assume-unchanged`. The command names them.
- The content of Git LFS files, which arrive as pointers. `git lfs pull` fetches what was pushed, once you install `git-lfs` in the workspace.
- Stashes, and branches with commits that are on no remote, in submodules. The command names those submodules.
- The content of submodules, until `git submodule update --init --recursive` runs in the workspace.
- Logins and API keys. The workspace uses its own.
- Running servers and background processes, and what a harness stores outside the conversation, such as subagent transcripts.
- The session's permission mode. The moved session starts with the workspace's default.

The moved agent gets the same list in its first message. Each list shows 20 names and how many more there are.

Outside a git repository, in a directory that its repository ignores, or when the repository is your whole home folder, the conversation moves alone, and the command says that no files went along.

The command refuses, before it sends anything, when the work can't move whole:

- A merge, rebase, cherry-pick, revert, `git am` or bisect is in progress, or conflicts aren't resolved.
- The repository contains another git repository that isn't a submodule.

It then says what the agent has to do before it runs the command again.

## Harnesses

| Harness | `harness` | Where you open it | How it moves |
|---|---|---|---|
| Claude Code | `claude` | A claude.ai link | hatch copies the conversation under a new id |
| Codex | `codex` | The Codex app: the workspace's machine, then the conversation. Codex may give it a new name, which the command prints | hatch copies the thread, and the threads it was forked from |
| OpenCode | `opencode` | OpenCode on a device [paired](remote-control.md#opencode) with the workspace | `opencode session export` and `import` |
| Antigravity CLI | `antigravity` | An antigravity.google.com link | hatch copies the conversation's database and files |
| Grok Build | `grok` | A terminal: `ssh` and `tmux` | hatch copies the session's directory |
| Pi | `pi` | A terminal: `ssh` and `tmux` | hatch copies the session's file |
| Scuttle | `scuttle` | The same thread in Scuttle | hatch sends the repository, and Scuttle moves the thread |
| T3 Code | `t3` | The same thread in T3 Code | T3 Code moves the thread and the git work |

Grok Build and Pi have no Remote Control that hatch can start, so the command prints an `ssh ... tmux attach` line instead of a link.

Grok Build and Antigravity can ask you something on their first start in a workspace, such as to sign in or accept their terms. hatch never answers that for you. The command prints how to open the terminal, and the conversation continues once you answered.

### Scuttle

Both machines must be linked in Scuttle. Scuttle's agent can move its own thread in releases after v0.11.0. With an older one, the agent tells you to move the thread from its menu.

The thread continues from a summary that Scuttle writes, not from the full conversation.

### T3 Code

T3 Code shows a card in the thread, and the thread moves only when you accept it, while your computer is still awake.

The two T3 environments must be linked. If they aren't, the agent asks you first: a link lets your computer control the workspace's T3 for 30 days.

In a thread that T3 Code or Scuttle runs, use `t3` or `scuttle`, whichever provider answers. The command stops when it finds itself inside one of them, but it can't tell for an OpenCode thread in T3 Code.

## Status

| What | Status |
|---|---|
| The command on macOS and Linux: git work, conversation, second run, newer work, unfinished git work, what stays, refused key, wrong host key | Tested by `internal/spawn/move_test.go`, `move_again_test.go`, `move_stays_test.go` and `move_threads_test.go` with a stand-in `ssh` |
| Receiving, supervising, waiting for a sign-in, idling, sleeping and waking | Tested by `scripts/workspace-smoke.sh` with stand-in CLIs |
| Claude Code resumes a copied conversation with its memory, and prints its link | Tried by hand with 2.1.356. Not tried through hatch |
| Codex 0.180.0, OpenCode 2.6.7, Pi 1.12.0 and Grok Build 2.0.30 resume a moved conversation in its new directory and answer the first message | Tried by hand with hatch's scripts, the real CLIs and a stand-in model. A Codex thread that ran with full access started with the workspace's default |
| A moved Codex thread shows in the Codex app, and a moved OpenCode session on a paired device | Not tried. Codex resumed on its app server, but without the connection to ChatGPT |
| Grok Build and Pi with a real sign-in or key | Not tried |
| Antigravity CLI 1.6.4 opens a moved conversation in its new directory | Tried by hand in print mode with a stand-in model. hatch looks for a link in the form Antigravity documents, which wasn't seen on a signed-in CLI, and what follows its first questions wasn't tried |
| Scuttle's agent moves its own thread | From [Scuttle's source](https://github.com/aidan-neel/scuttle/pull/538). Not tried with a workspace |
| T3 Code moves a thread with its git work | Tried by hand between two environments on one computer. Linking a workspace over an SSH tunnel wasn't tried |

## Limits

- A conversation can take up to 1 GiB, and the repository's history up to 2 GiB.
- A shallow clone is refused. Run `git fetch --unshallow` first.
- A submodule with changes that aren't pushed is refused.
- A workspace that already has the conversation doesn't take it a second time. Once you quit a moved session, only Claude Code can move into the same workspace again.
- For Antigravity, the command can't tell whether the conversation went on after it moved. It says so when you run it again.
- Every moved session that you didn't quit starts again each time its workspace wakes. Quit the ones you are done with.
- `move_session` refuses a session that already runs in a workspace.
