# Contributing to hatch

Bug reports, fixes, docs, and features are welcome. This page covers how to set up, check, and send a change.

Report a security problem privately, as [SECURITY.md](SECURITY.md) describes, not in an issue.

## Before you start

- For a bug, open an issue with the [bug report form](https://github.com/Harville-Labs/hatch/issues/new?template=bug_report.yml).
- For a feature or a change in behavior, open an issue with the [feature request form](https://github.com/Harville-Labs/hatch/issues/new?template=feature_request.yml) first, so we can agree on the approach before you write it. A change a maintainer asked for, or asked an agent for, needs no issue.
- A typo or a small docs fix needs no issue.

Read [AGENTS.md](AGENTS.md) for the layout. The rules each change must keep are enforced by `scripts/check.sh`, whose failures name the fix.

## Set up

You need:

- Go, at the version in `go.mod`.
- [xfmt](https://harville-labs.github.io/xfmt/), at the version in `xfmt.toml`. Run `xfmt .` to format and to run every linter, type check and custom check in `xfmt.toml`.
- Docker, for the images and the end-to-end test.
- [kind](https://kind.sigs.k8s.io/), `kubectl`, and `jq`, for the end-to-end test.
- `helm`, Node at the version in `web/.nvmrc`, and [uv](https://docs.astral.sh/uv/), for the checks.

Clone the repository and run the check:

```sh
git clone https://github.com/Harville-Labs/hatch.git
cd hatch
scripts/check.sh
```

## Check your change

Run the check command before every commit. CI runs the same script, with xfmt in a job of its own:

```sh
scripts/check.sh
```

It runs `xfmt --check .`, then what a linter can't do: govulncheck, the Go and web tests, the chart tests and the strict docs build. Each failure names its fix.

Run the end-to-end test when you change the gateway, the API, the idler, the chart, the images, or anything in `examples/`:

```sh
test/e2e/run.sh
```

It creates its own kind cluster, installs agent-sandbox and the chart, and proves SSH, waking, isolation, Docker workspaces, the MCP tools, builds, and idle suspension. It touches no other cluster. CI runs it as three groups in parallel; `HATCH_E2E_GROUP=gateway`, `web` or `lifecycle` runs one of them. Set `HATCH_E2E_KEEP=1` to keep the cluster for debugging.

Other commands:

```sh
scripts/generate.sh                   # regenerate charts/hatch/crds after changing api/
scripts/workspace-smoke.sh            # build the workspace image and test SSH against it
uv run --group docs zensical serve    # preview the docs at http://localhost:8000
```

## Write the change

- Make one logical change per pull request. Put an unrelated fix in its own pull request.
- Add or change a test for every behavior change. Name the test after the behavior, for example `TestConnectRefusesWithoutWaking`.
- If your change breaks a rule a test or check enforces, change the check in the same pull request.
- Update `docs/` in the same pull request when behavior, a chart value, or a command changes.
- Add a line to `CHANGELOG.md` under `## [Unreleased]` for a change users will notice. Start it with **Breaking:** if it breaks chart values, the `User` CRD, or a client. If users won't notice it, end the last commit message with `Changelog: none`.
- Keep files under 500 lines. Split a file by responsibility before it passes that.
- Leave out comments the code can say itself.

## Commit and open a pull request

Write commit messages and pull request titles as [Conventional Commits](https://www.conventionalcommits.org/): `type(scope): subject`, with the subject in the imperative mood and no trailing period. The scope is the area you changed, for example `gateway`, `api`, `chart`, `idler`, or `docs`:

```text
fix(gateway): refuse a key line with options
```

Fill in the pull request template. Link the issue with `Closes #<number>`, and list the commands you ran under **How it was tested**. Pull requests are squash-merged, and the title becomes the commit on `main`.

## Code of conduct

Everyone who takes part follows the [code of conduct](CODE_OF_CONDUCT.md).

## License

hatch is licensed under [Apache-2.0](LICENSE). A contribution you submit is licensed under the same terms, as section 5 of the license says.
