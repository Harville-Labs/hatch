# Templates and repositories

A workspace can clone a git repository into `~/work` and run a setup command there when it first starts. A template saves those settings, with the image, size, Remote Control harness and the rest, under a name, so a new workspace for the same project is one click or one MCP call.

| Step | Status |
|---|---|
| `create_workspace`, `save_template` and the web API check a template's settings with the same rules as a create | Tested by `internal/control` and `internal/api` unit tests |
| A workspace clones its repo, at its branch, into `~/work/<repository name>` and runs its setup command there, as you | Tested by `scripts/workspace-smoke.sh` against a local repository, and on kind by `prove_templates` in `test/e2e/templates.sh` against a git server on the cluster's network |
| A later start keeps the clone and doesn't run a command that succeeded again | Tested by `scripts/workspace-smoke.sh` |
| A failed clone or setup command shows on the workspace page, in `get_workspace` and in `wait_workspace` | Tested by unit tests, `scripts/workspace-smoke.sh`, and on kind by `prove_templates` |
| A private repository clones with the GitHub or GitLab account linked on the Account page | The clone uses git's credential helper from [GitHub and GitLab](github-gitlab.md). Not tried against a real private repository |

## Clone a repository into a new workspace

On **New workspace**, open **Repository** and fill in:

- **Clone**: the repository's URL. `https://`, `http://` and `ssh://` URLs work, and so does `git@github.com:org/app.git`. A URL with a user, password or token in it is refused, because it would be saved in plain text.
- **Branch**: the branch to check out. Empty checks out the repository's default branch.
- **Setup command**: a shell command to run once in the clone, such as `npm ci` or `uv sync`. It runs in a login `bash` as you, with your [credentials](web.md#your-provider-credentials) in its environment. Without a repository, it runs in `~/work`.

Over MCP, give `create_workspace` the same settings as `repo`, `branch` and `setup`:

```json
{"name": "app", "remoteControl": ["claude"], "repo": "https://github.com/org/app.git", "setup": "npm ci"}
```

The clone goes to `~/work/<repository name>`, such as `~/work/app`. Remote Control harnesses start in `~/work`, so an agent finds the project one folder down. The repository, branch and setup command are set when the workspace is made and can't change later.

A private repository on GitHub or GitLab clones as the account you linked on the **Account** page. Link it before you create the workspace, or the clone fails. An `ssh://` URL needs a key in the workspace that the forge accepts, and trusts the host's key the first time it connects.

## Follow it

`hatch-setup` in the workspace does the work each time the workspace starts:

1. It clones the repository unless `~/work/<repository name>` is already a clone. It tries 3 times, and moves the clone into place only once it is complete.
2. It runs the setup command unless the command already succeeded once.
3. It reports `cloning`, `clone-failed`, `setting-up`, `setup-failed` or `ready`.

The workspace page's **Repository and setup** section shows the state. `get_workspace` reports it as `setupStatus`, and `wait_workspace` waits for `ready` along with Remote Control, or stops at a failure and says what to do.

When it fails, the output is in the workspace's log on its page and in `~/.local/state/hatch/setup.log`. Fix the cause, for instance link GitHub on the **Account** page, then run this over SSH, or sleep and wake the workspace:

```sh
hatch-setup
```

A folder at `~/work/<repository name>` that isn't a git clone is left alone and reported as `clone-failed`. Move it away and run `hatch-setup` again.

A workspace on an image older than this release, or one built from such an image, has no `hatch-setup`: it clones nothing, and its status stays empty.

## Save a template

On **New workspace**, fill in the form, then type a name under **Save these settings as a template** and select **Save template**. Saving a name you already have replaces that template. A template holds everything on the form except the workspace's name.

Your templates are listed under **Templates** on the **Workspaces** page. Each one has:

- **Create**, which makes a workspace from it at once, with a name hatch picks, and opens its page.
- **Edit**, which opens **New workspace** filled in from it. Change what you like, then create a workspace or save the template again.
- A delete button. Workspaces made from a template keep running unchanged when you delete it.

**New workspace** also has **Start from** when you have templates, which fills the form from one.

Over MCP, `save_template` saves one, `list_templates` lists them, `delete_template` deletes one, and `create_workspace` takes `template`:

```json
{"template": "app", "ttl": "8h"}
```

Any setting you give beside `template` replaces the template's. A `true` from the template, such as `docker`, can't be turned off this way: save another template instead.

A template is checked when you save it, as `create_workspace` would check it, and again when you use it. An image your administrator no longer allows, for instance, is refused when you create from the template.

## Where templates live

Templates are yours: no other User sees them or can create from them. They are stored in your `User`, in `spec.templates`, at most 32 of them. An administrator can see them with `kubectl get user <you> -o yaml`, and can give a User templates by writing that field, for a team that shares one setup. See [Users](../operate/users.md).
