# Gemini CLI

Gemini CLI is Google's earlier CLI agent. Since June 18, 2026, it works only with a paid Gemini API key, a Gemini Enterprise Agent Platform key, or a Code Assist Standard or Enterprise license. Other accounts moved to [Antigravity CLI](antigravity.md).

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: `npm install -g` ran over `ssh dev`, and `gemini --version` printed `0.73.0` |
| Authenticate | Not tested: no Google credentials |
| Add the hatch MCP server | Tested: `gemini mcp add` wrote the configuration below |
| Leave it running | Not tested: no Google credentials |

## Install

```sh
ssh dev 'npm install -g @google/gemini-cli'
ssh dev 'gemini --version'
```

npm's global prefix in the workspace is `~/.local`, so `gemini` lands in `~/.local/bin`.

## Authenticate

Set `GEMINI_API_KEY`, or put it in `~/.gemini/.env`. For Vertex AI, set `GOOGLE_CLOUD_PROJECT`, `GOOGLE_CLOUD_LOCATION`, and `GOOGLE_APPLICATION_CREDENTIALS` to a service account key file. Browser sign-in needs a browser that can reach the workspace, so use a key over SSH.

## Add the hatch MCP server

`gemini mcp add` writes to the project by default. Pass `-s user` to add the server for every project:

```sh
gemini mcp add -s user hatch ssh -T hatch@hatch.example.com
```

That writes this to `~/.gemini/settings.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"]
    }
  }
}
```

In a folder you haven't trusted, Gemini CLI shows stdio servers as disconnected until you run `gemini trust`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `gemini` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
gemini -p --approval-mode=yolo "fix the failing test" >~/task.log
gemini -p -r latest "now update the changelog"
```

## Limits

- npm skips the install scripts of two dependencies, `@github/keytar` and `node-pty`, unless you allow them. `gemini --version` ran without them. Whether its shell tool needs `node-pty` wasn't tested. To run the scripts, install with `npm install -g --allow-scripts=@github/keytar,node-pty @google/gemini-cli`.
- `gemini -p` exits with code 53 when it reaches its turn limit.
