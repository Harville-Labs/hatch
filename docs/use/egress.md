# Limit what a workspace reaches

Give a workspace a list of domains and it reaches those and nothing else on the internet. Use it for an agent that reads untrusted code or web pages. Your administrator has to turn this on for the cluster; until then hatch refuses the setting and says so. See [Limit egress](../operate/egress.md) for how it is enforced and what it doesn't stop.

Over MCP, give `create_workspace`, `save_template` or `update_workspace` an `egress`:

```json
{"name": "agent", "egress": {"allow": ["github.com", "*.githubusercontent.com", "registry.npmjs.org"]}}
```

| `egress` | The workspace reaches |
|---|---|
| left out, on a create | Your administrator's default, which may be the whole internet. |
| left out, on an update | What it reached before. |
| `{"allow": ["api.example.com"]}` | Only that host. |
| `{"allow": ["*.example.com"]}` | Every host under `example.com`, at any depth, and not `example.com` itself. |
| `{"allow": []}` | Nothing outside. SSH to it still works. |
| `{"unlimited": true}` | The whole internet. Refused when your administrator set a ceiling. |

A new list holds within a few seconds, with no restart, and an open connection to a host you removed ends within half a minute. Turning the limit on or off restarts the workspace's pod. `get_workspace` shows the list as `egress`.

The web app has no field for it. A template that has one keeps it when you edit the template or create from it there.

In a limited workspace:

- Programs go out through the proxy in `HTTPS_PROXY`. Looking a name up yourself, as `dig` or `ping` does, fails: there is no DNS.
- A refused host answers 403. Ask for a longer list from your own computer.
- hatch's MCP tools only read, sleep, wake and reconnect. A process inside can't change `egress`, create a workspace, start a task elsewhere, or build an image, because each would be a way around the limit.
- Your administrator can let it use a credential it can't read: the proxy adds the credential to requests to one host. Call that host as usual, with any value where a tool insists on a key.

Remote Control and agent CLIs need their vendor's domains on the list.
