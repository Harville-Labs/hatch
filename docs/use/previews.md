# Preview a web server

Run a web server in a workspace and open it in your browser, without an SSH tunnel. Each port of each workspace has its own address:

```text
https://<port>-<workspace>.preview.example.com
```

So a dev server on port 3000 in workspace `dev` is at `https://3000-dev.preview.example.com`. `get_workspace` answers the pattern as `preview`, so an agent can give you the link. It is absent when your administrator hasn't [turned previews on](../operate/web.md#previews), or when the workspace's name is longer than 57 characters.

The server may listen on `localhost` only. Nothing needs to be opened up.

## Who can open it

Only the workspace's owner, signed in to hatch. The first visit goes through the web app, and signs you in if you aren't. After that the browser stays signed in to that preview for 12 hours. hatch has no public previews: to show one to someone else, deploy it.

A script or an agent sends an [API token](orchestrators.md#make-a-token) in the `X-Hatch-Token` header:

```sh
curl -H "X-Hatch-Token: $HATCH_TOKEN" https://3000-dev.preview.example.com/health
```

hatch removes that header and its own cookies before the request reaches your server. Your server's own cookies and `Authorization` header pass through.

## Waking a workspace

Opening a preview of a sleeping workspace wakes it, and the page reloads until it runs. The server you had started is gone by then, so start it again, or have [`setup`](templates.md) or a boot script do it.

A page left open in a tab doesn't wake the workspace with its background requests; only a visit or a call with a token does. A running server keeps its workspace awake, like any [process](sleep-and-wake.md#what-counts-as-busy).

## What your server sees

- `Host` is `localhost:<port>`, so dev servers that check it, such as Vite, accept the request. `X-Forwarded-Host` and `X-Forwarded-Proto` hold the public address.
- WebSockets work, so hot reload does too. They, and every request that changes something, must come from the preview's own pages. Another site, or another preview, gets `403`.

## When it doesn't open

| Answer | Fix |
|---|---|
| "nothing listens on that port" | Start the server, or check its port. |
| "the workspace started before hatch served previews" | Put the workspace to sleep and wake it. |
| "you have no such workspace" | You are signed in as someone else, or the name is wrong. |
