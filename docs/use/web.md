# The web app

The web app lets you create and manage your workspaces in a browser, without an MCP client. You sign in with your organization's OpenID Connect provider, the same one the [HTTPS endpoint](mcp-https.md) uses. The web app calls the same code as the MCP tools, so ownership, quotas, and the image allow-list work the same.

The web app is off unless your administrator turns it on. See [Web app](../operate/web.md).

## What you need from your administrator

- The web app's address, such as `https://hatch.example.com/`. It is the host of the HTTPS endpoint.
- Your account at the provider mapped to your `User`. Until it is, sign-in sends you back with a message that no User maps your account.

## Sign in

Open the address and choose **Sign in**. The app sends you to the provider's sign-in page, then back. You stay signed in for up to 30 days while the provider keeps renewing your session. **Sign out** ends the session in this browser only. It doesn't sign you out of the provider.

## Pages

- **Workspaces** lists your workspaces with their state, how long they have run or slept, and each Remote Control harness's progress. Each opens its own page. With four or more, a search box finds them by name, image or harness, and **All**, **Running** and **Asleep** narrow the list. The list and each workspace's page refresh by themselves while the tab is open, and at once when you come back to it.
- **Add machine** asks first how you'll use it. **Remote Control** creates a workspace for one agent app, the one you pick, and shows its progress until it connects. **SSH** shows the one line to tell your agent, which connects your computer with [`connect_computer`](connect.md#from-a-new-computer), and the URL of the hatch MCP server to add to it, each with a copy button. Below them are the SSH settings, guides for agent apps over SSH, and a form to paste a key by hand.
- **New workspace** offers a **CPU architecture** under Options when the cluster has nodes of both `amd64` and `arm64` that can run workspaces. It is hidden otherwise, and **Any node** is the default. Under **Repository** it takes a git repository to clone, a branch and a setup command, and below the form it saves the settings as a template. **Start from** fills the form from a template. See [Templates and repositories](templates.md).
- **Templates**, on the Workspaces page once you have one, creates a workspace from a template in one step, opens it on **New workspace** to edit, or deletes it.
- A **workspace's page** shows its state, its repository and setup command and how they went, its Remote Control harnesses, how to connect over SSH (folded away on a Remote Control workspace), its logs, and its desktop if it has one. Edit, Sleep, Wake and Delete are at the top.
- **Account** holds what serves all your workspaces: agent logins, GitHub and GitLab, the model servers OpenCode uses, your computers and SSH keys, your credentials, and your quota.

## What you can do

| Action | Same as the MCP tool |
|---|---|
| See your workspaces, their state, size, and the `ssh` command for each | `list_workspaces` |
| See one workspace with its `~/.ssh/config` entry | `get_workspace` |
| See your quota and what your workspaces count against it | `get_quota` |
| Create a workspace from an allowed image and a size, or from a template | `create_workspace` |
| Save, list and delete templates | `save_template`, `list_templates`, `delete_template` |
| Change a workspace's image, size, or ttl | `update_workspace` |
| Put a workspace to sleep, or wake it | `sleep_workspace`, `wake_workspace` |
| Reconnect Remote Control in one workspace or in all of them. See [Reconnect](remote-control.md#reconnect) | None |
| Delete a workspace and its home volume, after typing its name | `delete_workspace` |
| Add and remove your SSH keys, and revoke a computer | `connect_computer`, `disconnect_computer` |
| Set and remove your provider credentials | None |

The edit form's image is **Default (latest release)**, which follows hatch's own image to each new release, or **A specific image**, which stays until you change it. The workspace's page shows which, and **Update pending** while its pod runs an older image. The edit form sets Remote Control to one harness or **Off**. A workspace that an agent gave several harnesses over MCP keeps them until you pick one, which replaces them all. Changing a running workspace's image or Remote Control restarts it: the edit form says so before you save. Its processes, agents and SSH sessions stop, and its home volume stays. The workspace's page reads **Restarting on** the image until the new pod is ready, then **Restarted: now running** it. A new size resizes the workspace in place when it can, and the page then reads **Resized in place**. When a new size has to restart it, such as for less memory, the page says why.

**Add machine** offers the images and sizes your administrator allows. An image listed without a tag accepts any tag or digest of it. A create past your quota is refused with the same message `create_workspace` gives. You see only your own workspaces. Another User's workspace is reported as missing, as over MCP.

Requesting a workspace from a warm pool, screenshots, and image builds are MCP only. The web app streams a desktop workspace's screen live instead: see [Watch a desktop](#watch-a-desktop). See [The MCP server](mcp.md).

## Your computers and SSH keys

**Account** lists your computers first: each one an agent connected with `connect_computer`, with the MCP client that connected it, when, when its key last logged in, and when it expires. The last login is recorded at most once an hour, so it can be up to an hour old. **Revoke** removes its key and ends its open SSH sessions within about a minute. An expired key is marked and no longer logs in; connecting the computer again replaces it. Below them are the keys you added by hand, each with its type, comment, and SHA256 fingerprint, the one `ssh-keygen -lf ~/.ssh/id_ed25519.pub` prints. To add one, paste the contents of your `.pub` file, one key at a time. The app refuses:

- a line that isn't a public key of type `ssh-ed25519`, `ecdsa-sha2-nistp256`, `-nistp384`, `-nistp521`, `ssh-rsa`, or their `sk-` security key forms;
- a line with `authorized_keys` options such as `from=` or `command=`, which hatch never honors;
- a key you already have, under any comment;
- a 33rd key: you may have 32.

A key you add logs in to every workspace you own within about a minute. Removing a key stops its next login and ends its open SSH sessions within about a minute. You can't remove your last key: add another first. Your quota and your provider identity stay with your administrator.

## Your provider credentials

**Credentials** holds the environment variables your agents need, such as `ANTHROPIC_API_KEY` or `GH_TOKEN`. Each one becomes an environment variable in every new SSH session in your workspaces, including `ssh dev cmd` and the shell inside `tmux`, within about a minute. A process already running keeps the values it started with.

The app shows names only. After you save a value, nothing in hatch shows it to you again: to change one, set it again. A name must start with a letter or `_` and hold only letters, digits, and `_`. Names that hatch, sshd, or the shell set in every session are refused: `PATH`, `LANG`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `PWD`, `OLDPWD`, `TERM`, `MAIL`, `DISPLAY`, `DOCKER_HOST`, `IFS`, `ENV`, `BASH_ENV`, `SHLVL`, `_`, and names starting `SSH_`, `HATCH_`, or `hatch_`. You can still remove one an administrator set. A value is at most 64 KiB, and all of them together at most about 1 MiB.

An agent connected to hatch's MCP server sets them with `set_credential`, lists their names with `list_credentials`, and removes one with `delete_credential`, except from inside a workspace, since a variable such as `LD_PRELOAD` would reach every other workspace. No tool answers a value.

To revoke a credential, remove it here, then rotate it at its provider: a workspace may have kept a copy. See [Use your provider credentials](agents.md#use-your-provider-credentials).

## Automate it

Every `/api/` route also takes a bearer token instead of the browser's cookie, so a script can do what the app does. The API accepts the same tokens as the [HTTPS endpoint](mcp-https.md): from the same provider, for the same audience, with an identity your `User` maps. hatch issues no tokens, so get one from your provider in whatever way your administrator allows. Then:

```sh
hatch=https://hatch.example.com
token=...   # a token the HTTPS endpoint would accept for you
auth="Authorization: Bearer $token"

curl -sf -H "$auth" "$hatch/api/workspaces"
curl -sf -H "$auth" -H 'Content-Type: application/json' \
  --data "$(jq -cn --arg key "$(cat ~/.ssh/id_ed25519.pub)" '{key: $key}')" "$hatch/api/keys"
curl -sf -H "$auth" -H 'Content-Type: application/json' -X PUT \
  --data "$(jq -cn --arg v "$ANTHROPIC_API_KEY" '{value: $v}')" "$hatch/api/env/ANTHROPIC_API_KEY"
curl -sf -H "$auth" "$hatch/api/env"
```

| Method and path | Body | Answer |
|---|---|---|
| `GET /api/session` | | Your User, quota, and the create form's options |
| `GET /api/workspaces` | | `{"workspaces": [...]}` |
| `GET /api/workspaces/<name>` | | One workspace, with its `sshConfig` |
| `POST /api/workspaces` | `{"name", "template", "image", "size", "disk", "ttl", "idleTimeout", "docker", "desktop", "arch", "remoteControl", "repo", "branch", "setup"}`, as `create_workspace` takes | `201` and the workspace |
| `GET /api/templates` | | `{"templates": [...]}` |
| `PUT /api/templates/<name>` | Any of `create_workspace`'s settings except `name` and `template` | Every template, with this one saved |
| `DELETE /api/templates/<name>` | | The templates left |
| `PATCH /api/workspaces/<name>` | Any of `{"image", "size", "ttl", "idleTimeout"}`, as `update_workspace` takes; `"image": "default"` follows hatch's default image, and `"ttl": "0"` removes the expiry | The workspace. A new image restarts a running workspace's pod; a new size resizes it in place when it can. `change` says `resized` or `restarted`, and `restartReason` why a new size restarted. |
| `POST /api/workspaces/<name>/wake`, `/sleep` | | The workspace |
| `GET /api/workspaces/<name>/wait?timeout=<d>` | | `{"workspace", "ready", "remoteControl", "next"}`, as `wait_workspace` answers, once the workspace runs and each Remote Control harness is connected or needs you, or after `timeout` (default 5m, at most 15m). Keep `timeout` under your proxies' read timeout and call it again while `next` starts with `still not ready`. |
| `GET /api/workspaces/<name>/desktop` | A WebSocket handshake from the web app's own origin | The desktop's VNC stream, which noVNC speaks. A request from another origin gets `403`, more than 2 streams `429`. |
| `GET /api/workspaces/<name>/logs?container=<c>&lines=<n>` | | `{"container", "containers", "log"}`: the last `lines` (default 500, at most 5,000, and at most 1 MiB) of one container's log. `container` defaults to `workspace`; `containers` lists the ones you can read. |
| `DELETE /api/workspaces/<name>?confirm=<name>` | | `{"deleted": "<name>"}` |
| `GET /api/keys` | | `{"keys": [{"fingerprint", "type", "comment", "line"}]}` |
| `POST /api/keys` | `{"key": "<one authorized_keys line>"}` | `201` and the new list |
| `DELETE /api/keys/<fingerprint>` | | The new list. URL-encode the fingerprint: `SHA256:ab/c+d` is `SHA256%3Aab%2Fc%2Bd`. |
| `GET /api/env` | | `{"names": [...]}` |
| `PUT /api/env/<NAME>` | `{"value": "..."}` | The new names |
| `DELETE /api/env/<NAME>` | | The new names |

Errors are `{"error": "<message>"}`: `401` for a missing or refused token or session, `404` for a workspace, key or template you don't have, `400` for a refused input, and `500` when the API can't reach Kubernetes. A token whose identity no User maps gets `401`, as on the HTTPS endpoint.

A token is as good as your password for these routes, and so is a signed-in browser: whoever holds either can add a key and then log in to your workspaces. Keep tokens out of shell history and logs, and check **Account** for a computer or key you don't know.

## Sign in a Remote Control harness

A workspace with Remote Control shows each harness's progress on its page: workspace running, installed, signed in, connected. While the workspace downloads a harness's CLI, the install step reads **Installing**. If every try fails, it reads **Install failed**, names the log that holds the installer's output, and offers **Retry install**. A harness that keeps failing to connect shows [the last error it printed](remote-control.md#why-a-harness-fails). A harness that waits for a sign-in says where to do it. A shared Claude Code login is linked once on **Account**. Codex and T3 Code have a **Sign in** button on the workspace page, which shows a link and a code to approve, each with a copy button. OpenCode uses the model servers you add on **Account**, a provider key under **Credentials**, or a sign-in over SSH. A login made over SSH shows there too, and the page checks again every few seconds. Once connected, the harness has a button that opens its app, and the page names what to pick there: Codex's machine name, or the workspace's name. A harness that keeps stopping before it connects reads **failed** and links to its logs. See [Remote Control](remote-control.md#sign-in-from-the-web-app).

## Read a workspace's logs

Open the **Logs** section of a workspace's page to read what each container of its pod wrote to stdout and stderr:

- `workspace`: sshd, which logs each connection, and hatch's activity reporter.
- `docker`: the Docker daemon, in a workspace with Docker.
- `desktop`: the X server, noVNC and the screenshot server, in a workspace with a desktop.
- `login`: the init container that prepares the shared login file, when your operator turns on [shared logins](logins.md).

It shows the last 500 lines. **Follow** reads them again every 5 seconds. A sleeping workspace has no pod, so it has no logs. A pod's logs end with it, so they reset at each restart.

Agents, Remote Control and login pods don't write there. Remote Control's supervisor writes `~/.local/state/hatch/remote-control-<harness>.log` in the workspace, and each harness prints its pairing codes and links in its tmux session. Read both over SSH. A shared sign-in from **Account** runs in a login pod whose output can hold a code, so the web app never shows its log, only its state. A sign-in from a workspace's page runs in the workspace, and hatch never logs its CLI's output there.

## Watch a desktop

A workspace with a desktop has a **Desktop** tab on its page. It streams the screen live with noVNC, view-only until you turn on **Take control**. See [Desktop workspaces](desktop.md#watch-or-take-over).

## Open a shell

The web app doesn't give you a shell. Workspaces you create in the browser are the same workspaces you reach over SSH, so you need an SSH key in your `User`: connect your computer or add a key on **Account**. A workspace's page lets you copy its `~/.ssh/config` entry and see short steps for Claude, Codex, and Cursor. [Connect your tools](connect.md) has the details.

!!! note "What was tested"
    `test/e2e/web.sh` signs in through a test issuer with curl and a cookie jar, then lists, creates, sleeps, wakes, and deletes a workspace, and checks that another User can't see it. It adds a key with the cookie, logs in to a workspace with it, removes it, and sees the next login refused. With a bearer token from the test issuer and no cookie, it lists workspaces, sets a credential, reads it with `printenv` in a new SSH session, and removes it. It doesn't drive a real browser or Authentik, and no token was obtained from Authentik.
