# Security policy

hatch gives coding agents SSH access to Kubernetes pods and keeps each user's workspaces apart. A flaw in that boundary is a vulnerability. Report it privately.

## Report a vulnerability

Report it through [GitHub private vulnerability reporting](https://github.com/Harville-Labs/hatch/security/advisories/new). Don't open a public issue, pull request, or discussion with the details.

Include:

- The hatch commit or version, and the chart values that matter.
- The steps that reproduce it, against a kind cluster from `test/e2e/run.sh` if you can.
- What an attacker gains, and which party in the [trust model](https://harville-labs.github.io/hatch/security/#who-hatch-trusts) they start as.

## Supported versions

hatch is before 1.0. Only the latest minor release gets security fixes. Until the first release, only `main` does.

| Version | Supported |
|---|---|
| Latest minor release | Yes |
| Older releases | No |

A fix lands on `main` and ships in a new patch release of the latest minor. Upgrade to get it.

## Scope

A hatch vulnerability is a flaw in code or configuration this repository ships: the gateway plugin, the hatch API, the idler, the workspace image, the Helm chart, or `scripts/create-keys.sh`. For example:

- A login to a workspace without the owner's key, or a wake with only a public key.
- One User seeing or changing another User's workspaces or builds through MCP.
- A token that the HTTPS endpoint accepts when it should refuse it.
- A workspace that reaches the Kubernetes API, a node, or another workspace despite the chart's NetworkPolicy and admission policies, on a cluster that meets the [prerequisites](https://harville-labs.github.io/hatch/operate/prerequisites/).
- A credential that leaks into a workspace or a build.

These are out of scope here. Report them to their own projects:

- A VM escape in Kata Containers or another runtime, or a container runtime flaw.
- A flaw in agent-sandbox, sshpiper, BuildKit, Kubernetes, or your network plugin.
- A cluster that doesn't meet the prerequisites, for example one without NetworkPolicy enforcement or one running under `isolation.allowRunc`.

The [Security](https://harville-labs.github.io/hatch/security/) page lists what hatch doesn't protect against, such as what an agent does inside its own workspace. Behavior listed there is not a vulnerability. If you think one of those limits is wrong, open a normal issue.

If you aren't sure where a flaw belongs, report it here and say so.

## What to expect

hatch is a small project with one maintainer. There is no security team and no on-call rotation.

- You get an acknowledgement within 7 days.
- A confirmed vulnerability is fixed as soon as a fix is ready, ahead of other work. There is no fixed deadline.
- The advisory is published on GitHub when the fix ships, with credit to you unless you ask otherwise.
- Please keep the details private until the advisory is published, or for 90 days after your report, whichever comes first.
