# Remote Control

A workspace is reachable only over SSH, through the gateway. Remote Control turns it into a device that claude.ai/code, the Claude apps, ChatGPT, T3 Code's apps, the OpenCode app, antigravity.google.com, or Scuttle's apps can drive from anywhere. The workspace keeps an outbound connection to the harness's service open, so nothing new listens in the cluster.

The workspace image has Codex and OpenCode, so they start at once. When a workspace starts, hatch installs each other harness you name whose CLI is missing, with the vendor's own installer, into your home directory. The CLI stays there across restarts and updates itself. A CLI you installed yourself is used as it is, ahead of [the image's](agents.md#the-agents-in-the-image). hatch then runs the remote-control command of each harness in a `tmux` session, and starts it again whenever it exits.

| Harness | `remoteControl` name | Command hatch runs | Signed in when | Login shared across workspaces | Source |
|---|---|---|---|---|---|
| Claude Code | `claude` | `claude remote-control --spawn=same-dir` | `~/.claude/.credentials.json` | Yes, with [shared logins](logins.md) | [Claude Code docs](https://code.claude.com/docs/en/remote-control) |
| Codex | `codex` | `codex remote-control --no-daemon` | `~/.codex/auth.json` | No | [Codex docs](https://learn.chatgpt.com/docs/remote-connections.md) |
| T3 Code | `t3` | `t3 serve --no-lan` | `~/.t3/userdata/secrets/cloud-relay-environment-credential.bin` | No: each workspace is its own T3 environment with its own key pair | [T3 Code remote access](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md), [CLI](https://github.com/pingdotgg/t3code/blob/main/docs/user/cli.md) |
| OpenCode | `opencode` | `opencode serve --service` | `opencode auth list` lists a provider, your credentials set a `*_API_KEY`, or `opencode models` lists a model of a provider its config sets, such as a [model server](harnesses/opencode.md#add-it-on-the-account-page) | No | [OpenCode docs](https://opencode.ai/docs/web/) |
| Antigravity CLI | `antigravity` | `agy --remote-control` | `agy login --status` exits 0 | No | [Antigravity docs](https://antigravity.google/docs/remote-control.md), [Antigravity](harnesses/antigravity.md#remote-control) |
| Scuttle | `scuttle` | `scuttle service run` | `~/.scuttle/cloud.json` | No: each workspace is paired as its own machine | [Scuttle Connect](https://github.com/aidan-neel/scuttle/blob/main/docs/connect.md), [Scuttle](harnesses/scuttle.md) |
| Grok Build | Not supported | | | | [Grok Build](harnesses/grok-build.md#remote-control) |
| Pi | Not supported | | | | [Pi](harnesses/pi.md#remote-control) |

In the web app, **Add machine** asks first whether you want Remote Control or SSH. Pick the harnesses, and the workspace page then shows each one's progress: workspace running, installed, signed in, connected. A harness that needs a sign-in links to where it happens: the **Account** page for a shared Claude Code login, a **Sign in** button on the workspace page for Codex, T3 Code and Antigravity, and the provider steps for OpenCode. Once connected, it shows a button that opens the harness's app and the name to pick there, and for OpenCode a **Pair a device** button.

An agent does the same with three MCP calls: `create_workspace` with `{"remoteControl": ["claude"]}`, then `wait_workspace`, which answers once each harness is connected or needs you, with its link or name.

The web app's `GET /api/session` lists the names in `options.remoteControl`, and again in `options.remoteControlHarnesses` with `shareable`, which says whether the harness's login may serve all your workspaces at once.

| Step | Status |
|---|---|
| `remoteControl` on `create_workspace` and `update_workspace` sets the annotation and the environment variable, and an empty list removes both | Tested by unit tests (`TestRenderRecordsRemoteControlInTheAnnotationAndTheWorkspaceEnvironment`, `TestRemoteControlIsSetShownAndTurnedOffThroughTheTools`) |
| A Remote Control workspace sleeps after its idle timeout once nobody drives its harness, and stays awake while someone does | Tested by unit tests (`TestInUse`, `TestTrackerCountsADrivenRemoteControlHarnessButNotAConnectedOne`, `TestRound`) and `scripts/workspace-smoke.sh` with a stand-in harness that idles and then runs on the CPU. The 1% threshold comes from a connected `claude remote-control` 2.1.346 in a hatch pod, which used about 0.2% of a CPU while nobody drove it. No harness was driven from its app in a test |
| A woken Remote Control workspace connects again | Tested by `scripts/workspace-smoke.sh`, which starts a new container on the same home directory and waits for `connected` |
| **Reconnect** starts a harness again without disturbing the others, skips one whose agent works unless you confirm, and wakes a sleeping workspace within your quota | Tested by unit tests (`TestBusyHarnessesNamesOnlyTheHarnessWhoseOwnSessionWorks`, `TestReconnectAsksTheHarnesssSupervisorAndSaysWhatHappened`, `TestReconnectAsksEachHarnessOfTheOwnersRunningWorkspace`, `TestReconnectWakesASleepingWorkspaceWithinItsQuota`) and `scripts/workspace-smoke.sh` with stand-in harnesses. No real harness with a dropped link was reconnected in a test |
| The supervisor reports each harness's state, and `get_workspace`, `list_workspaces` and the web app show it as `remoteControlStatus` | Tested by `scripts/workspace-smoke.sh` (the state files and the activity report) and unit tests (`TestRoundRecordsRemoteControlStatus`, `TestViewShowsTheRemoteControlStatusOfTheWorkspacesOwnHarnesses`). Not run on a cluster |
| The web app's workspace page runs `codex login --device-auth` and `t3 up --connect --yes --headless` in the workspace and shows their link and code, a pasted code finishes `claude auth login`, sign-out removes the login and stops Remote Control, and a login made over SSH shows without hatch running it | Tested by unit tests with stand-in CLIs that print what the real ones print (`TestADeviceSignInShowsItsURLAndCodeAndEndsSignedIn`, `TestASignInThatWritesItsLoginAndThenFailsCountsAsSignedIn`, `TestASignInOverSSHShowsWithoutHatchRunningIt`, `TestLogoutSignsOutAndStopsRemoteControl`, `TestASignInRunsInTheOwnersWorkspaceWithItsTokenAndSeesSSHLogins`), by `scripts/workspace-smoke.sh` against the image, and in a browser on a kind cluster with codex-cli 0.177.4 and t3 v0.1.16. No device code was approved: the approval was stood in for by writing the login file |
| The supervisor waits for the login, answers Claude Code's two first-run questions, starts the command in `~/work` in `tmux` session `remote-control-<harness>`, reports `connected` at each harness's ready line with claude's link or codex's machine name, reports `failed` after three quick exits, and starts it again after it exits | Tested by `scripts/workspace-smoke.sh` with stand-in `claude` and `codex` scripts that print what the real ones print |
| A `failed` harness says why without showing a code, token or link, its tries come further apart, and a reconnect or a new sign-in ends the wait | Tested by unit tests (`TestReasonIsTheLastErrorAHarnessPrinted`, `TestReasonNeverCarriesASecretOfASignIn`, `TestOnlyAFailedHarnessSaysWhy`, `TestAFailedHarnesssReasonReachesOnlyItsOwner`), `HarnessCard.test.ts` and `scripts/workspace-smoke.sh` with a stand-in `codex`. The real `claude remote-control` 2.1.346 without a network prints `Error: connect ECONNREFUSED 127.0.0.1:9` and exits 69, tried by hand |
| `reconnect_workspace` does over MCP what **Reconnect** does, and an agent can't restart its own workspace's harnesses by accident | Tested by unit tests (`TestReconnectWorkspaceSkipsAnAgentThatWorksUnlessForced`, `TestReconnectWorkspaceWakesASleepingWorkspace`, `TestAnAgentInAWorkspaceDoesntRestartItselfByAccident`) |
| The supervisor installs a missing CLI from its installer URL, retries a failed download four times with backoff, reports `install-failed`, and installs again on **Retry install**; it leaves a CLI the user installed alone | Tested by `scripts/workspace-smoke.sh` against a stand-in installer, and by unit tests (`TestRetryInstallAsksOnlyASupervisorThatGaveUpToTryAgain`, `TestAFailedInstallStopsWaitAndRetryInstallStartsItAgain`) |
| A Remote Control workspace downloads the real Claude Code with its installer and then waits for its sign-in | Tested on a kind cluster by `prove_computers` in `test/e2e/computers.sh`. The T3 Code installer wasn't run by the supervisor; `test/e2e/agents.sh` runs the Claude Code, Codex and OpenCode installers over SSH |
| A new workspace uses the image's Codex and OpenCode, installs neither, and waits for their sign-in | Tested by `scripts/workspace-smoke.sh` with the real CLIs and an empty home volume |
| `create_workspace` with only `remoteControl`, then `wait_workspace`, answers once claude is installed and waits for its sign-in | Tested on a kind cluster by `prove_computers` in `test/e2e/computers.sh`, without a Claude login |
| `claude remote-control --spawn=same-dir` connects from a Kata workspace pod, asks its two questions once per folder, and two pods on one login connect at once | Tried by hand on a cluster with a claude.ai login, not in CI |
| `codex remote-control --no-daemon` reaches ChatGPT from a workspace | Not tested: no ChatGPT login. The ready line hatch waits for, `This machine is available for remote control as <name>`, comes from the CLI's own strings |
| The supervisor starts `t3 serve --no-lan` once its T3 Connect credential exists and `opencode serve --service` once it has a provider, and reports each connected on its line | Tested by `scripts/workspace-smoke.sh` with stand-in `t3` and `opencode` scripts |
| Each harness starts with the owner's credentials as they are then, and the supervisor restarts `opencode serve --service` when the Account page's model servers change | Tested by `scripts/workspace-smoke.sh` with a stand-in `opencode` |
| A keyless model server from the Account page counts OpenCode as signed in | Tested by unit tests (`TestCheckReadsTheWorkspacesOwnLogin`) and on a kind cluster by `prove_web_model_servers` in `test/e2e/modelservers.sh`, with the real OpenCode CLI |
| `t3 up --connect --yes --headless` signs a workspace in to T3 Connect, and `t3 serve --no-lan` then registers its relay tunnel | Tried by hand on a cluster in a Kata pod with t3 v0.1.16: `t3 status` showed `T3 Connect on`. Not in CI, and hatch's supervisor didn't run it there. Driving Claude Code or Codex from the T3 mobile app wasn't tried |
| The supervisor turns on OpenCode's relay and starts `opencode serve --service`, and the sign-in server's pairing link is one-time | Tried by hand with opencode v2.5.1 in the workspace image under Docker: the supervisor installed it and turned on the relay, the sign-in server answered an `https://<id>.opentunnel.xyz/auth/connect/<code>` link, the link redeemed once through the relay for a session token, and a second use got `401`. The sign-in server's route and the API's are tested by `TestTheSignInServerPairsOpenCodeFreshForTheTokensHolderOnlyWithNoStore` and `TestAPairingLinkGoesOnlyToTheOwnerUncachedAndIsNeverLogged` with a stand-in service, and `scripts/workspace-smoke.sh` pairs through a stand-in. Opening the link in the OpenCode app wasn't tried |
| The supervisor starts `agy --remote-control` once `agy login --status` exits 0, reports it connected on its line, and keeps it connected after the screen redraws | Tested by `scripts/workspace-smoke.sh` with a stand-in `agy`. The real agy 1.5.30 installed and waited for its sign-in on a kind cluster; no Google account signed it in, so it never connected |

## Turn it on

Pass `remoteControl` to `create_workspace` with the harnesses you want, from `claude`, `codex`, `t3`, `opencode`, `antigravity` and `scuttle`:

```json
{"name": "dev", "image": "ghcr.io/harville-labs/hatch/workspace:latest", "remoteControl": ["claude"]}
```

To change it on an existing workspace, call `update_workspace` with the new list. An empty list turns it off:

```json
{"name": "dev", "remoteControl": []}
```

A change restarts a running workspace's pod, as a new image does, and takes effect when it starts again. The home volume stays. `get_workspace` and `list_workspaces` show the list as `remoteControl`.

## Sign in once

Each workspace needs the harness signed in. You can sign in from the web app or over SSH, and either shows in both. When your operator turns on [shared logins](logins.md), one Claude Code login serves all your workspaces: link it once on the **Account** page. A Codex, T3 Code or Antigravity login always belongs to one workspace.

### Sign in from the web app

Open the workspace's page. Its **Remote Control** section lists each Remote Control harness, whether the workspace holds its login, and its Remote Control state, and it checks again every few seconds while open.

- **Codex** and **T3 Code**: **Sign in** runs `codex login --device-auth` or `t3 up --connect --yes --headless` in the workspace and shows the link and the code it prints, each with a copy button. Open the link, enter the code, and approve. The page shows `signed in` once the CLI writes its login, and Remote Control starts within 30 seconds. For Codex, turn on device code login in your ChatGPT security settings first.
- **Claude Code**: **Sign in** runs `claude auth login` and shows its link; paste the code the page shows back.
- **Antigravity**: **Sign in** runs `agy login --no-browser` and shows its Google link; sign in and paste the code the page shows back. With shared logins on, this is the same sign-in as on the **Account** page, and it signs in every workspace at once.
- **Scuttle**: **Sign in** runs `scuttle pair --force --no-service` and shows its link and code. Approve it with the Scuttle account your apps use.
- **OpenCode** has no sign-in of its own to run. It counts as signed in once `opencode auth list` lists a provider, your [credentials](harnesses/index.md#provider-credentials) set a provider key such as `ANTHROPIC_API_KEY`, or its config sets a provider, as a [model server on the Account page](harnesses/opencode.md#add-it-on-the-account-page) does, keyless or not. Until then, the page shows the `opencode auth login` command. Once it is connected, **Pair a device** pairs a phone or browser; see [OpenCode](#opencode).

**Sign out** runs `codex logout`, `agy logout` or `scuttle unpair --force`, empties T3 Code's or Claude Code's login file, and stops that harness's Remote Control. Signing out of a shared Claude Code login signs out every workspace, and the supervisor stops Remote Control in each within 30 seconds. **Start over** replaces a sign-in whose code expired. When hatch can't check a login, the page says `can't verify` rather than guessing. Signing in from the web app needs a workspace that runs; one whose Remote Control was turned on before this release has no sign-in server until you save its Remote Control again, which restarts it.

The API carries the same steps: `GET /api/workspaces/<name>/sign-ins`, `POST /api/workspaces/<name>/sign-ins/<harness>` to start, `POST .../<harness>/code` with `{"code": "..."}`, `DELETE .../<harness>` to sign out, and `POST .../<harness>/install` to retry a harness whose install failed.

### Sign in over SSH

For Claude Code, log in with your claude.ai subscription:

```sh
ssh -t dev claude auth login
```

`claude auth login` prints a sign-in link to open in a browser on your own machine and saves the login in `~/.claude/.credentials.json`. Remote Control needs this browser login. An API key and a `claude setup-token` token can't start it, and the supervisor unsets `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, and `CLAUDE_CODE_OAUTH_TOKEN` for it, since they would take precedence over the login. Other sessions keep them.

For Codex, sign in with a device code or a copied login, so `~/.codex/auth.json` exists. See [Codex](harnesses/codex.md#authenticate).

For Antigravity, run `ssh -t dev agy login --no-browser`, open the link, and paste the code back.

For Scuttle, run `ssh -t dev scuttle pair --force --no-service` and approve the code it prints in Scuttle under **Settings → Connect & Account**.

For T3 Code and OpenCode, see [T3 Code](#t3-code) and [OpenCode](#opencode) below.

The supervisor checks every 30 seconds for the CLI on `PATH`, and then runs `hatch-login --check <harness>`, the same check the web app uses. It looks for the login file of a harness that has one: `~/.claude/.credentials.json` for Claude Code, `~/.codex/auth.json` for Codex, `~/.t3/userdata/secrets/cloud-relay-environment-credential.bin` for T3 Code, and `~/.scuttle/cloud.json` for Scuttle. OpenCode has no login file: it counts as signed in with a provider key in your credentials or a provider in `opencode auth list`. Antigravity counts as signed in when `agy login --status` exits 0.

## First-run questions

Claude Code asks two questions on a terminal the first time: whether to trust `~/work`, and whether to enable Remote Control. The supervisor answers both in `~/.claude.json` before it starts claude, so nothing waits for you. The command runs in `~/work`, because Claude Code never saves trust for the home directory. Put your projects there, or under it.

## Check on it

While the workspace runs, `get_workspace`, `list_workspaces` and the web app show each harness's state in `remoteControlStatus`, such as `{"claude": "connected"}`:

| State | Meaning |
|---|---|
| `installing` | Its CLI isn't in the image or on `PATH`, so the supervisor is running the vendor's installer. It tries five times, waiting 20 seconds, then 40, 80 and 160 between tries. |
| `install-failed` | All five tries failed. The installer's output is in `~/.local/state/hatch/remote-control-<harness>.log`. **Retry install** on the workspace's page tries five more times, and so does a restart. Installing the CLI over SSH yourself works too: the supervisor picks it up. |
| `waiting-login` | It isn't signed in: its login file is missing or empty, or OpenCode has no provider. A session that ran is stopped when its login goes. |
| `starting` | Its `tmux` session runs, but hasn't printed its ready line yet. |
| `connected` | Its session printed its ready line: Claude Code's `Code anywhere with the Claude mobile app or <link>`, Codex's `This machine is available for remote control as <name>`, T3 Code's `tunnel connection registered`, OpenCode's `server listening`, Antigravity's `Remote control on for this session.`, or Scuttle's `Scuttle is running at <address>`. For Scuttle that means its server is up and the workspace is paired, not that Scuttle Connect answered. For OpenCode that means its server is up; its relay can take a minute more. A harness stays `connected` until its session ends, even once its screen no longer shows the line. |
| `failed` | Its session ended before its ready line three times in a row. The workspace's page and `remoteControlMessage` say [why](#why-a-harness-fails), and the supervisor keeps trying. |

When it is connected, the web app's sign-ins and `wait_workspace` carry `remoteControlUrl`, the link Claude Code printed to its environment under `https://claude.ai/code`, and `remoteControlName`, the machine name Codex shows in ChatGPT or the environment name Scuttle shows. Pick a Claude Code workspace by that link or by the workspace's name, which is also its host name. hatch never passes a pairing code, token or one-time link on to `wait_workspace`, MCP or a log, and filters them out of [the reason a harness failed](#why-a-harness-fails). The one exception is OpenCode's pairing link, which the workspace page asks for when you pair a device; see [OpenCode](#opencode).

The supervisor writes the state to `~/.local/state/hatch/remote-control-<harness>.state`, the workspace's activity report passes it on, and the idler records it on the Sandbox about once a minute. It can lag by that much, and a stopped workspace shows none.

A harness that prints a sign-in link, pairing code or QR code prints it in its session. Read it there:

```sh
ssh -t dev tmux attach -t remote-control-<harness>
```

Starts, waits for a login and failures are logged with a timestamp. Once a harness has failed six times in a row, only a new reason and every twelfth failure are logged. A log over 256 KiB loses its older half:

```sh
ssh dev cat ~/.local/state/hatch/remote-control-claude.log
```

`ssh dev tmux ls` lists the running sessions. When a connected command exits, for example after about 10 minutes without a network connection, the supervisor starts it again within 10 seconds.

### Why a harness fails

When a session ends before it connects, the supervisor keeps one line of what it printed: its last error, or its exit code when it printed nothing hatch can show. The workspace's page shows the line on a `failed` harness, the log has it, and `wait_workspace` and `GET /api/workspaces/<name>/sign-ins` answer it as `remoteControlMessage`. It is gone once the harness connects or you reconnect it.

A harness prints codes and links in the same place, so hatch is strict about that line. It never uses a line that names a code, token, key or password, and it replaces links with `[link]` and anything shaped like a code, a key or an email address with `[hidden]`. That can hide a harmless word, or leave only `it stopped with exit code 1`. To see everything, run the harness's command in `~/work` over SSH.

The supervisor waits 10 seconds before the second try, then 20, 40, 80 and 160, and 5 minutes between later ones. It checks every 10 seconds, so a try can start that much later. A reconnect ends the wait at once. A changed login file or credential ends it within about 10 seconds. After either one, and after a connection, the waits start from 10 seconds again. For Antigravity, which has no login file hatch knows, reconnect after you sign in again.

A workspace that has run since before this release does neither until it sleeps and wakes once.

## Reconnect

A harness can lose its link to its app and still read `connected`, because the state stays until its session ends. Reconnect ends the session and starts it again:

- On the workspace's page, **Reconnect** on a harness restarts that one. **Reconnect all** does so for each harness of a workspace that has several.
- On the **Workspaces** page, **Reconnect all** covers all your Remote Control workspaces, whatever the list shows. It wakes those that sleep and reconnects those that run. It leaves workspaces without Remote Control alone, since `ssh` wakes them, and expired ones.

A harness whose agent works, by the measure in [Sleep](#sleep), isn't restarted. The workspace's page asks first whether to stop the agent, and the **Workspaces** page skips it and says so. That measure is CPU use, so an agent that only waits for a long answer can look idle, and a harness that just started can look as if its agent works. A process the agent put in a session of its own, such as with `setsid`, outlives the reconnect. Agent tasks run outside these sessions and go on.

The harness reads `starting` within a few seconds and `connected` about 10 seconds later. If it isn't signed in, hatch checks its login again at once. After a failed install, hatch tries the install again. Conversations that [`move_session`](move.md) brought keep their own sessions, but a moved Codex conversation starts again with Codex, because it runs through Codex's Remote Control.

A workspace that has run since before this release can't reconnect until it sleeps and wakes once.

An agent does the same with the `reconnect_workspace` tool: see [the MCP server](mcp.md#reconnect_workspace).

The API's route is `POST /api/workspaces/<name>/reconnect`. Its body is empty for every harness, or `{"harness": "claude", "force": true}`, where `force` restarts one whose agent works. It answers one outcome for each harness: `reconnecting`, `installing`, `waking`, `starting`, `busy`, `needs-sign-in`, or `failed` with a `message`.

## Sleep

A Remote Control workspace sleeps after its idle timeout once nobody drives it, like any other workspace. A connected harness that waits for you doesn't keep it awake. One that works does: it counts while it and the commands it runs use at least 1% of a CPU over 10 seconds, as they do while an agent streams a reply or runs a tool. See [What counts as busy](sleep-and-wake.md#what-counts-as-busy).

A sleeping workspace is offline to claude.ai, ChatGPT and the other apps. Wake it from the web app, with `wake_workspace`, or with an `ssh`. Each harness starts again when the workspace starts, and its state goes back to `connected`. Claude Code reconnects to the same environment. Its `ttl` and `sleep_workspace` still stop it too.

To keep a Remote Control workspace awake while you are away, give it a longer `idleTimeout`, or `never`, with `update_workspace`. See [Change the idle timeout](sleep-and-wake.md#change-the-idle-timeout).

## Codex

`codex remote-control` is experimental upstream. hatch runs it as `codex remote-control --no-daemon`, which keeps the app server in the foreground. OpenAI documents pairing a phone only from the ChatGPT desktop app.

## T3 Code

T3 Code drives other agents' CLIs, so a T3 workspace needs Claude Code, Codex, or both installed and signed in there too. Their logins work as on their own pages, and a Claude Code login can be [shared](logins.md). The phone pairs through T3 Connect, T3 Code's relay, which reaches the server through an outbound tunnel.

`t3 up` signs in to T3 Connect and then installs a systemd user service. A workspace has no systemd user manager, so that step fails with `user-manager-unavailable` and the CLI says to keep `t3 serve --no-lan` running instead. That is the command hatch runs. Sign in from the workspace's page in the web app, or once over SSH, after creating the workspace with `"remoteControl": ["t3"]`:

```sh
ssh -t dev claude auth login
ssh -t dev t3 up --connect --yes --headless
```

The last command prints a link to `https://accounts.t3.codes/device` and a code, and waits up to 10 minutes. Open the link, sign in to your T3 account, and approve the code. It prints `Signed in to T3 Connect as <you>`, then the service error, which you can ignore. The sign-in writes `~/.t3/userdata/secrets/cloud-relay-environment-credential.bin`, and within 30 seconds the supervisor starts `t3 serve --no-lan`. `ssh dev t3 status` shows `T3 Connect on`.

Sign in to Codex the same way if you want T3 to drive it. Then sign in to the same T3 account in the T3 Code mobile app, and the workspace appears there. If T3 Connect asks a new device for a code, approve it with `ssh dev t3 auth connect-device approve <code>`.

Each workspace is its own T3 environment, with its own credential and key pair, so it signs in on its own. If [your credentials](harnesses/index.md#provider-credentials) set `ANTHROPIC_API_KEY`, `t3 serve` inherits it, and Claude Code ranks an API key above its browser login.

## OpenCode

OpenCode's Remote Control is its shared background service plus a pairing per device ([OpenCode docs](https://opencode.ai/docs/web/)). `opencode service start` runs the service as a detached `opencode serve --service` on `127.0.0.1:49374`. hatch runs that same command in `tmux` so it is started again when it exits, and `opencode service status` recognizes it. `pair` and `service` need the v2 CLI, which the image has. Set up a model provider as on [OpenCode](harnesses/opencode.md#authenticate-with-a-hosted-provider).

Before it first starts the service, the supervisor runs `opencode service set remote true`. That is the question `opencode pair --remote` asks on a terminal: whether to expose the server to the internet through the OpenTunnel relay at `opentunnel.xyz`, end to end encrypted and guarded by the server's password. Turning on Remote Control for OpenCode in hatch answers yes. The relay is `opentunnel.xyz` unless you set `OPENTUNNEL_API` in the service with `opencode service set env`; check that your organization allows it.

### Pair a device

On the workspace's page, once OpenCode is `connected`, **Pair a device** asks the workspace's OpenCode service for a fresh one-time link, as `opencode pair --remote` does, and shows it with a QR code. Scan the code with the OpenCode app, or open the link in a browser. The link works once and expires in 5 minutes. The page counts down and clears it then, when you press **Done**, or when you leave the page. Pair each phone or browser once; press **Pair a device** again for the next one.

If the relay isn't up yet, the page says so; try again in a minute. Over SSH, `opencode pair --remote --yes` still works and prints the same kind of link.

OpenCode can't list paired devices or remove one. Each paired browser or app stays signed in until the server's password changes, which signs out every device ([OpenCode docs](https://opencode.ai/docs/web/)). To do that:

```sh
ssh dev opencode service set password "$(openssl rand -hex 24)"
```

That stops the service, and the supervisor starts it again with the new password within a few seconds.
