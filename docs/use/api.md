# Build on the hatch API

An app can list, create, wake and delete your workspaces, run agents in them and log in to them, all from its own screens. It uses the HTTP API at `/api/v1` on your hatch's web address, such as `https://hatch.example.com/api/v1`. The API needs the [web app](../operate/web.md) turned on.

The [OpenAPI document](openapi.json) describes every route and field. Your hatch serves its own at `/api/v1/openapi.json`, without a sign-in, so you can generate a client from it.

Within v1, hatch may add routes, optional inputs and answer fields, so ignore fields you don't know. It never removes or renames one.

## Connect an app

An app gets a token of its own through the OAuth device flow ([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)), so nobody copies a token by hand and most OAuth libraries can do it. An app needs no registration.

1. Ask for a code. `client_id` is your app's name, which the user sees, and `scope` is what it needs:

    ```sh
    curl https://hatch.example.com/api/v1/connect/device -d client_id=Scuttle -d scope='read workspaces ssh'
    ```

2. Show the answer's `user_code`, and open `verification_uri_complete` in the user's browser. They sign in to hatch, compare the code, and select **Connect**.
3. Ask for the token every `interval` seconds:

    ```sh
    curl https://hatch.example.com/api/v1/connect/token -d client_id=Scuttle \
      -d grant_type=urn:ietf:params:oauth:grant-type:device_code -d device_code=<device_code>
    ```

    The answer is `authorization_pending` until the user decides, then `access_token`, once. Keep it in the system's keychain.

4. Send it with every request, as `Authorization: Bearer <access_token>`.

The code works for 10 minutes and the token for 90 days. After that, or once the user disconnects the app, requests get a 401: connect again. To get another scope sooner, have the user disconnect the app first. Connected twice, it counts as two apps, and the second can't reuse the first one's computer name or key.

## Scopes

Ask only for what your app uses.

| Scope | Lets the app |
| --- | --- |
| `read` | See workspaces, tasks and their answers, templates and quota |
| `workspaces` | Create, change, wake, sleep and delete workspaces |
| `tasks` | Start, follow up and stop agent tasks |
| `ssh` | Register an SSH key that logs in to every workspace and to hatch's MCP server |

Only `read` keeps an app away from the user's credentials. A workspace's setup command and an agent both run with the user's credentials, and an SSH key reaches everything in every workspace.

An app's token works on `/api/v1` only, not on MCP, previews or the web app's own routes. It can't read or change credentials, keys the app didn't add, or tokens. An app with `ssh` can do most of that anyway, through hatch's MCP server.

## Add a machine to your app

1. Once per computer, make a key pair and register the public key, with the `ssh` scope:

    ```sh
    curl https://hatch.example.com/api/v1/computers -H "Authorization: Bearer $TOKEN" \
      -d '{"computer":"laptop-scuttle","publicKey":"ssh-ed25519 AAAA..."}'
    ```

    The key ends with the app's token, and hatch removes it when the user disconnects the app. Add `identityFile`, the private key's path, to get `~/.ssh/config` entries in the answer.

2. Create the workspace, and wait for it:

    ```sh
    curl https://hatch.example.com/api/v1/workspaces -H "Authorization: Bearer $TOKEN" -d '{"name":"api-work","wait":true}'
    ```

    It answers when the workspace is `ready`, or after 45 seconds. Then call `GET /workspaces/api-work/wait` until `ready` is true. `next` says what it waits for, in words for the user. If `blocked` is true, waiting longer won't help until the user does what `next` says.

3. Connect over SSH as user `api-work`, to the `host` and `port` that `GET /account` answers in `ssh`. Pin its `hostKey`, which every workspace answers with, so ssh doesn't have to trust the first login. A login wakes a sleeping workspace.

## Disconnect an app

On the web app's **Account** page, under **Apps and API tokens**, select **Disconnect**. The app's token and the SSH keys it added stop working. Workspaces it made stay. An app does the same to itself with `DELETE /app`, which needs no scope: call it when the user disconnects hatch in your app.

You can also use your own API token from that page on `/api/v1`. It isn't limited by scopes.
