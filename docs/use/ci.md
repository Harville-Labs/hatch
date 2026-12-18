# CI jobs

A GitHub Actions or GitLab CI job can create a hatch workspace, use it, and then delete it or hand it to a person. The job proves who it is with the identity token its CI platform issues for it, so no hatch secret is stored in the repository or in CI settings.

A workspace beats the runner when the job needs to:

- **Hand off.** An agent job does the work in a workspace and leaves it running. The job then posts the workspace's page or Remote Control link on the issue or pull request, so a person or another agent can pick it up.
- **Use more than the runner has.** A desktop for browser and UI tests, Docker inside a Kata VM, more CPU or memory, arm64, or time past the job's timeout.
- **Reach the cluster's network.** The workspace runs next to services that only the cluster can reach, without a self-hosted runner.

Ordinary build-and-test jobs should stay on the runner.

## How a job signs in

1. The job asks its platform for an identity token whose audience is the hatch API's URL, such as `https://hatch.example.com`. On GitHub the job needs `permissions: id-token: write`. On GitLab the job declares `id_tokens`.
2. The job sends the token as `Authorization: Bearer <token>` to the web API's workspace routes.
3. hatch checks the token's signature against the issuer's published keys, its audience, and its expiry. It then finds the first rule in the chart's `api.ci.rules` whose issuer and claims the token matches, and acts as that rule's User. A token that no rule matches gets `401`.

The workspace belongs to that User and counts against that User's quota. It shows in the User's web app and in `list_workspaces`, like any other workspace.

## Trust a repository

An operator adds rules to the chart's values. Each rule names an issuer, the claims a token must hold, and a User:

```yaml
api:
  ci:
    rules:
      # Jobs on main in one GitHub repository act as ada.
      - issuer: https://token.actions.githubusercontent.com
        claims: {repository: my-org/my-repo, ref: refs/heads/main}
        user: ada
      # Jobs in the agents environment of any repository of my-org act as bob.
      - issuer: https://token.actions.githubusercontent.com
        claims: {repository_owner: my-org, environment: agents}
        user: bob
      # Protected-branch jobs in one gitlab.com project act as ada.
      - issuer: https://gitlab.com
        claims: {project_path: my-group/my-project, ref_protected: "true"}
        user: ada
```

- The issuer must match the token's `iss` claim exactly. GitHub's is `https://token.actions.githubusercontent.com`. GitLab's is the instance's URL, such as `https://gitlab.com` or `https://gitlab.example.com`.
- Each claim must hold exactly that string. GitHub lists its claims in [OpenID Connect](https://docs.github.com/en/actions/concepts/security/openid-connect), and GitLab lists its claims in [ID token authentication](https://docs.gitlab.com/ci/secrets/id_token_authentication/).
- Each rule must pin one of `repository`, `repository_id`, `repository_owner`, `repository_owner_id`, `project_path`, `project_id`, `namespace_path`, `namespace_id`, or `sub`. Otherwise the rule would trust every job that GitHub or GitLab signs for. To trust a whole organization or group, pin `repository_owner` or `namespace_path`.
- The first rule that matches wins. Put narrow rules before broad ones.
- A rule can't trust `api.http.issuer`, the provider that people sign in with.

Pin more than the repository. Anyone who can push a branch can run a workflow on it, so pin `ref` to a protected branch, or pin `environment` to a GitHub environment with required reviewers. GitHub gives no identity token to pull requests from forks.

The rules need `api.http.enabled` and `api.web.enabled`, because jobs call the web API. Every value is in the [values reference](../operate/values.md#ci-jobs).

## What a job's token can do

A job's token reaches only these routes:

- `GET /api/workspaces`, `POST /api/workspaces`, `GET`, `PATCH` and `DELETE /api/workspaces/<name>`
- `POST /api/workspaces/<name>/wake` and `POST /api/workspaces/<name>/sleep`
- `GET /api/workspaces/<name>/wait?timeout=50s`, which answers as `wait_workspace` does
- `GET /api/workspaces/<name>/logs` and `GET /api/workspaces/<name>/sign-ins`

Every other route answers `403`. A job can't add SSH keys, set credentials, start sign-ins, use the operator routes, or call the MCP endpoint, even when its User is an operator.

The API logs every request a job's token makes at info level, allowed or refused. Each line holds the User, the method and path, the issuer, and the token's `repository`, `project_path`, `ref`, `environment`, `workflow_ref`, `run_id`, `run_attempt`, `pipeline_id` and `job_id` claims, where the token has them. The token itself is never logged.

## Use it from GitHub Actions

The action at `action/` creates the workspace and waits until it runs. When the job ends, its post step deletes the workspace, even when the job fails or is cancelled. With `keep: true`, the post step leaves the workspace for hand-off.

```yaml
permissions:
  contents: read
  id-token: write
jobs:
  ui-tests:
    runs-on: ubuntu-latest
    steps:
      - id: hatch
        uses: Harville-Labs/hatch/action@<commit sha> # <release tag>
        with:
          url: https://hatch.example.com
          desktop: true
          ttl: 2h
      - run: echo "Testing in ${{ steps.hatch.outputs.name }}"
```

The action's inputs are `url`, `name`, `image`, `size`, `disk`, `ttl`, `arch`, `docker`, `desktop`, `remote-control`, `wait`, `wait-minutes`, and `keep`. They mean what the same fields of `create_workspace` mean. Its outputs are:

| Output | Value |
|---|---|
| `name` | The workspace's name. |
| `page` | The workspace's page in the web app, `<url>/workspaces/<name>`. |
| `ssh` | The `ssh` command that opens a shell in the workspace, for someone whose key is on its User. |
| `ready` | `true` when the workspace runs and each Remote Control harness is connected. |
| `next` | What hatch says to do next, such as sign a harness in. |
| `remote-control-url` | The first Remote Control harness's link, once it is connected. |
| `remote-control-name` | The name that the harness's app shows the workspace under. |

The action runs on Linux and macOS runners with `curl` and `jq`, which GitHub's hosted runners have.

### Hand off a workspace

Posting the hand-off is the workflow's job. Pass the outputs through `env`, never straight into the script, so the text can't run as shell:

```yaml
on:
  issues:
    types: [labeled]
permissions:
  contents: read
  id-token: write
  issues: write
jobs:
  agent:
    if: github.event.label.name == 'agent'
    runs-on: ubuntu-latest
    steps:
      - id: hatch
        uses: Harville-Labs/hatch/action@<commit sha> # <release tag>
        with:
          url: https://hatch.example.com
          remote-control: claude
          ttl: 24h
          keep: true
      - run: gh issue comment "$ISSUE" --body "$BODY"
        env:
          GH_TOKEN: ${{ github.token }}
          ISSUE: ${{ github.event.issue.html_url }}
          BODY: |
            A hatch workspace is ready for this issue: ${{ steps.hatch.outputs.page }}
            Remote Control: ${{ steps.hatch.outputs.remote-control-url || steps.hatch.outputs.next }}
            SSH: `${{ steps.hatch.outputs.ssh }}`
```

Issue events run on the default branch, so this job's `ref` is `refs/heads/main`. When the User has a [shared Claude login](logins.md), Claude's Remote Control connects without anyone signing in. Otherwise `next` says which sign-in the workspace waits for, and the person who picks it up signs in on the workspace's page.

## Use it from GitLab CI

`gitlab/hatch.yml` is a CI template with inputs. hatch's source is on GitHub, so include the template by URL, pinned to a release tag or commit, and give the same tag or commit as `ref`:

```yaml
include:
  - remote: https://raw.githubusercontent.com/Harville-Labs/hatch/<tag>/gitlab/hatch.yml
    inputs:
      url: https://hatch.example.com
      ref: <tag>
      desktop: true
      ttl: 2h

ui-tests:
  extends: .hatch
  image: alpine:3.22
  before_script:
    - apk add --no-cache curl jq
    - !reference [.hatch, before_script]
  script:
    - echo "Testing in $HATCH_NAME, $HATCH_PAGE"
```

The `.hatch` job declares the `HATCH_ID_TOKEN` ID token with the URL as its audience. Its `before_script` downloads `action/hatch.sh` at `ref` and creates the workspace. The job's script then has `HATCH_NAME`, `HATCH_PAGE`, `HATCH_SSH`, `HATCH_READY`, `HATCH_NEXT`, `HATCH_REMOTE_CONTROL_URL` and `HATCH_REMOTE_CONTROL_NAME`. Its `after_script` deletes the workspace, even when the job fails, unless the `keep` input is `true`. The job's image needs `curl` and `jq`. To post a hand-off note on a merge request, the job needs a GitLab token with the `api` scope, because `CI_JOB_TOKEN` can't write notes.

## Reach the workspace from the job

hatch's API offers no command to run in a workspace. A job uses a workspace in one of these ways:

- **Remote Control.** Set `remote-control`. The agent in the workspace connects out to its harness's service, so the runner needs no route to the workspace. This is the way to hand off.
- **MCP inside the workspace.** Every workspace has its own MCP key, so an agent in it can call hatch's tools. See [From inside a workspace](mcp.md#from-inside-a-workspace).
- **The web API.** The job can wait for, wake, sleep, update, and read the logs of its workspaces.

### SSH from a hosted runner

A GitHub-hosted or GitLab.com runner can reach the API's public URL, but often not the gateway's SSH port. On many clusters, the gateway's port is open only on the LAN. The `ssh` output is then for a person on that network, not for the job. For the job to use SSH, the operator does both of these:

1. Expose the gateway to the runner. Either give Service `hatch-gateway` a public address, for example with `gateway.service.type: LoadBalancer` or a TCP entrypoint on a public ingress controller, or run the job on a self-hosted runner, or on a runner joined to a private network such as a tailnet, that reaches the gateway. Then set `api.sshHost` and `api.sshPort` to the address that the runner uses.
2. Give the job a key on the User. A job's token can't add keys, so the private key must be a CI secret whose public half is in the User's `spec.sshKeys`. That is the stored secret this design otherwise avoids, so prefer Remote Control.

The gateway accepts only keys listed on a workspace's User, whoever can reach it. [Security](../security.md#logging-in-to-someone-elses-workspace) lists its checks.

## Workspaces a job leaves behind

A cancelled job still runs the GitHub post step and GitLab's `after_script`. A runner that dies runs neither, so set `ttl`. When the ttl ends, the workspace stops and keeps its home. The idler also puts a workspace to sleep once nothing has kept it busy for `idler.timeout`, including a Remote Control workspace that nobody drives.
