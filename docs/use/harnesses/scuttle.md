# Scuttle

[Scuttle](https://github.com/aidan-neel/scuttle) runs Claude Code, Codex, OpenCode and other agents, and shows the agents of all your machines in one list, on desktop, web and iOS. A hatch workspace can be one of those machines.

| Step | Status |
|---|---|
| Pair | Tested by hand with the scuttle 0.10.0 CLI built from source, against the Scuttle Connect stub in Scuttle's own tests: `scuttle pair --force --no-service` printed its code and link, and saved `~/.scuttle/cloud.json` once approved |
| Run | Tested the same way: `scuttle service run` listed the machine as online. With nobody driving it, it used about 0.3% of a CPU, below the 1% that keeps a workspace awake |
| Sign out | Tested the same way: `scuttle unpair --force` removed the machine and its credentials |
| Install, and pair with the real Scuttle Connect | Not tested: no Scuttle account |
| hatch's supervisor and sign-in | Tested with stand-in `scuttle` scripts, by `scripts/workspace-smoke.sh` and `TestAScuttlePairingShowsItsCodeAndSignOutUnpairsTheMachine` |

## Show a workspace in Scuttle

Create the workspace with `"remoteControl": ["scuttle"]`, or pick Scuttle under **Add machine** in the web app. hatch installs Scuttle on the first start and waits for you to pair it:

1. On the workspace's page, select **Sign in to Scuttle**. Over SSH, run `ssh -t dev scuttle pair --force --no-service`.
2. Open the link, or enter the code in Scuttle under **Settings → Connect & Account**.

The workspace then shows up under its own name in Scuttle on every device signed in to the same account, and again after each sleep once it wakes. You pair each workspace once.

Scuttle drives the agent CLIs in the workspace, so sign in to one of those too, such as [Claude Code](claude-code.md) or [Codex](codex.md).

## Without a Scuttle account

Scuttle 0.10 can also reach a machine over SSH. [Connect your computer](../connect.md) first, and run `ssh dev` once from the machine that runs Scuttle. In Scuttle, open **Settings → Environments**, select **Add SSH host**, and pick the workspace from your SSH config. Install Scuttle in the workspace before that:

```sh
ssh dev 'curl -fsSL https://api.usescuttle.com/install.sh | sh'
```

A workspace added this way doesn't sleep while Scuttle is open: Scuttle keeps an SSH tunnel to every saved host, starts its server there, and connects again when the tunnel drops, which wakes a sleeping workspace. Use Remote Control for a workspace that should sleep.

## Limits

- If you remove the machine in Scuttle's own settings, hatch still shows it as signed in and `connected`. Select **Sign out** on the workspace's page, then pair it again.
- Scuttle can't wake a workspace that sleeps. It shows as offline until you wake it with `ssh dev`, the web app or `wake_workspace`.
- Other processes in the workspace can reach Scuttle's server on `127.0.0.1:4310`, which has no login of its own.
- The image doesn't include Scuttle, because its repository has no license that lets hatch redistribute it.
