# AGENTS.md

Guide for AI coding agents and the humans reviewing their work in this repository. The shared standards (the `AGENTS.md` of the hl agents plugin) apply too. This file adds to them and can tighten them; it departs from one only where it names the rule and why.

## What this repo is

hatch makes Kubernetes pods usable as SSH hosts for coding agents: an sshpiper gateway plugin that wakes agent-sandbox `Sandbox` pods and pipes SSH to them. Open source (Apache-2.0). [docs/architecture.md](docs/architecture.md) is the design.

## Commands

```sh
scripts/check.sh    # everything CI runs; must pass before every commit
```

## Things not to do

- Don't fork agent-sandbox or sshpiper. Use their published APIs, and send upstream the changes hatch needs.
