# VS Code with Cline or Roo Code

VS Code's Remote - SSH extension opens a workspace as a remote folder. Cline and Roo Code are agent extensions that run inside VS Code. Cline also has a CLI that runs in the workspace without VS Code.

| Step | Status |
|---|---|
| Connect | Not tested: VS Code wasn't driven |
| Install the Cline CLI | Tested: `npm install -g cline` ran over `ssh dev`, and `cline version` printed `3.0.76` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Tested for the Cline CLI: `cline mcp add` wrote the configuration below. Not tested for the extensions |
| Leave it running | Not tested |

## Connect

Install the **Remote - SSH** extension, run **Remote-SSH: Connect to Host...**, and pick the workspace's `~/.ssh/config` alias. See [Connect your tools](../connect.md#vs-code). VS Code installs its server in `~/.vscode-server` in the workspace. The workspace has the `bash`, `tar`, and `curl` it needs.

Then install Cline or Roo Code from the Extensions view. Most extensions install and run in the workspace, not on your machine, while a Remote-SSH window is open.

## Install the Cline CLI

```sh
ssh dev 'npm install -g cline'
ssh dev 'cline version'
```

## Authenticate

In the extensions, pick a provider and paste its API key in the extension's settings.

The Cline CLI takes the key on the command line and doesn't read a key variable:

```sh
cline auth -p anthropic -k "$ANTHROPIC_API_KEY" -m <model>
```

## Add the hatch MCP server

For the Cline CLI:

```sh
cline mcp add hatch --yes -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.cline/data/settings/cline_mcp_settings.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "transport": {
        "type": "stdio",
        "command": "ssh",
        "args": ["-T", "hatch@hatch.example.com"]
      }
    }
  }
}
```

The Cline extension keeps its MCP servers under `mcpServers` in its own MCP settings, which you edit from the extension. Roo Code reads `mcpServers` from its global `mcp_settings.json` or from `.roo/mcp.json` in the project, with `command` and `args` as above. Neither extension's docs say whether a stdio server starts in the workspace or on your machine in a Remote-SSH window. If it starts in the workspace, the workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

An extension's agent stops when VS Code disconnects. To keep an agent working while you're away, run the Cline CLI in `tmux`. See [Leave an agent running](leave-running.md). Cline runs headless when its output is redirected or piped:

```sh
cline "fix the failing test" >~/task.log
```

The Cline CLI approves every tool call by default. Resume a session with `cline --id <session>`.

## Limits

- VS Code's server keeps the workspace awake while VS Code is connected.
- Set `CLINE_TRUST_WORKSPACE=1` to let the Cline CLI run in a folder it hasn't been told to trust.
