# Web app

The web app lets people create and manage their workspaces in a browser. It's off by default. It runs in the hatch API, on the same port and host as [MCP over HTTPS](mcp-https.md), and needs that endpoint on. People sign in with the same OpenID Connect provider, and each identity maps to a `User` through `spec.oidc`, exactly as for a token. See [The web app](../use/web.md) for what people can do with it.

## How sign-in works

The OAuth client is confidential, and a browser can't hold its secret, so the API runs the sign-in itself:

1. `GET /auth/login` sends the browser to the provider's authorization endpoint with a random `state`, a PKCE challenge (S256), and a `nonce`. It keeps all three in a sealed cookie, `hatch_login`, for 10 minutes.
2. The provider sends the browser back to `/auth/callback`. The API checks `state`, trades the code for tokens with the client secret and the PKCE verifier, and checks the ID token and its `nonce`. It then maps the ID token's issuer and subject to a User, as it does for a bearer token.
3. The API puts the provider's ID token and refresh token in a sealed cookie, `hatch_session`, and sends the browser to `/`. An identity no User maps, or that two Users map, goes to `/?signin=unmapped` instead. Every other failure goes to `/?signin=failed`.

On each request, the API checks the session's ID token again and maps it to a User. A request with an `Authorization: Bearer` header is checked as the HTTPS endpoint checks a token instead, with no cookie, so scripts can call every `/api/` route. See [Automate it](../use/web.md#automate-it). When the ID token has expired, it uses the refresh token once and re-seals the cookie. hatch issues no tokens of its own. [Security](../security.md#the-web-apps-session) describes the cookies.

## Turn it on

Make a Secret with the OAuth client's secret in the release namespace. It must be at least 32 bytes, because the API derives its cookie key from it:

```sh
kubectl -n hatch create secret generic hatch-web --from-literal=client-secret=<client-secret>
```

Then turn the web app on beside the HTTPS endpoint:

```sh
helm upgrade hatch charts/hatch -n hatch --reuse-values \
  --set api.web.enabled=true \
  --set api.web.clientSecret.name=hatch-web
```

The chart then:

- Sets the API's `--web-dir` to `/web`, where the API image holds the built app, and mounts the client secret read-only at `/etc/hatch/web/client-secret`.
- Signs in as `api.web.clientID`, or as `api.http.audience` when that's empty. The ID token's `aud` must be that client ID.
- Adds path `/` (Prefix) to Ingress `hatch-api`, so every path besides `/mcp` and `/.well-known/oauth-protected-resource` reaches the web app.

The chart refuses to render with `api.web.enabled` and no `api.http.enabled`, or with no `api.web.clientSecret.name`. Every value is in the [values reference](values.md#web-app).

The **Desktop** tab streams a desktop over a WebSocket at `/api/workspaces/<name>/desktop`. Every proxy between browsers and the API must pass WebSocket upgrades: most ingress controllers do by default, and a CDN such as Cloudflare needs WebSockets turned on. A proxy may close a stream that has carried nothing for a while (Cloudflare does after about 100 seconds), and the web app reopens it by itself.

The redirect URI is `<scheme>://<host>/auth/callback`, where scheme and host are those of the MCP endpoint's URL (`api.http.url`, or `https://<api.http.ingress.host>/mcp`). Register it on the OAuth client.

Rotating the client secret signs everyone out: their cookies were sealed with a key derived from the old secret.

## Set up Authentik

Use the provider you made for [MCP over HTTPS](mcp-https.md#set-up-authentik):

1. Add `https://<host>/auth/callback` as a redirect URI on the provider, beside claude.ai's.
2. Under **Advanced protocol settings**, add the `offline_access` scope mapping to the provider's scopes, so Authentik issues refresh tokens. Without it, a session ends when its ID token expires, after the provider's **Access token validity**.
3. Make the Secret from the provider's Client Secret, and turn the web app on as above.

!!! warning "Not tested against Authentik"
    The end-to-end test signs in through a test issuer, not Authentik. The redirect URI and the `offline_access` mapping above follow Authentik's provider settings, which weren't driven while writing this page.

## What people can change

With the web app on, each person manages their own:

- **SSH keys**: the API patches only `spec.sshKeys` of the caller's User. Quota, `spec.oidc`, labels, and annotations stay yours, and admission policy `hatch-api-users.<namespace>` refuses the API changing them.
- **Credentials**: the API creates or patches the caller's `hatch-env-<user>` Secret and answers with names only. See [Give a user credentials](users.md#give-a-user-credentials).

The API's Role gains `patch` on Users and Secrets for this, and still can't `get`, `list`, or `watch` a Secret. Admission policy `hatch-api-secrets.<namespace>` refuses its writes to any other Secret. [Security](../security.md#a-stolen-session-cookie-or-token-adds-a-key) covers what a stolen session can do with this.

## Operators

An operator sees every User and workspace on the **Operator** page at `/admin`, and can sleep, wake or delete any workspace. List the Users who may in the chart:

```yaml
api:
  operators: [ada]
```

An operator is a User, so they sign in as themselves, through the web app or with a bearer token. hatch reads no groups claim: the list of User names in the chart is the whole rule. The API refuses everyone else with `403` on every `/api/admin` route, and the page shows the link only to operators.

| Route | What it does |
|---|---|
| `GET /api/admin/workspaces` | Every workspace: owner, state, image, size, limits, disk, Docker and desktop, Remote Control harnesses and their state, when it was created, when its state last changed, and when it expires. |
| `GET /api/admin/users` | Every User: quota and what their workspaces count against it (the sum `create_workspace` checks), how many SSH keys and connected computers they have, when one of their keys last logged in, and whether they can sign in to the web app. |
| `POST /api/admin/workspaces/<name>/sleep`, `.../wake` | Suspend or resume any workspace. |
| `DELETE /api/admin/workspaces/<name>?confirm=<name>` | Delete any workspace and its home volume. `confirm` must repeat the name. |

The answers never hold a key, a fingerprint, an OIDC identity, a sign-in token, an SSH config or a credential name. The workspace list shows when a workspace's state last changed, not when someone last used it: hatch records only when each key last logged in.

The API logs each operator action at info level, done or refused, as `operator action` with `audit=true`, the operator's User name, the action, the workspace and its owner:

```sh
kubectl -n hatch logs deploy/hatch-api | grep '"msg":"operator action"'
```

Keep `logging.level` at `info` or `debug`, or these lines aren't written. They live as long as your cluster keeps the pod's logs; ship them to your log store to keep them longer.

## Check it

Open `https://<host>/`. The app sends you to sign in. After you sign in, `GET /api/session` returns your User, your quota, and the create form's options.

!!! note "What the end-to-end test runs"
    `test/e2e/web.sh` turns the web app on against the test issuer, over plain HTTP through a port-forward. With curl and a cookie jar, it signs in as one User and lists, creates, sleeps, wakes, and deletes a workspace. It checks that a second User can't see or delete that workspace, that an unmapped subject comes back with `signin=unmapped`, and that a cross-origin write gets `403`. It adds an SSH key in the session, logs in to a workspace with it, removes it, and sees the next login refused. With a bearer token and no cookie, it sets a credential, reads it with `printenv` in a new session, and removes it. As the API's ServiceAccount, it checks that a patch of `hatch-gateway-keys` and a change to a User's quota are refused, with no key data in the answer, and that the ServiceAccount can't read Secrets. `test/e2e/operator.sh` then sets `api.operators` to the second User, checks that the first User gets `403` from every `/api/admin` route, that the operator lists her workspace and her quota with no key or OIDC subject in the answer, sleeps and deletes it, and that the API logged both actions with the operator's name. The Ingress, TLS, and a real browser weren't run.

The API logs why it refused a sign-in or a session only at debug level, which `kubectl logs` doesn't show. It logs failures to reach the provider or Kubernetes at error level.

## Previews

Previews give every port of every workspace an address that only its owner can open. See [Preview a web server](../use/previews.md).

1. Pick a domain beside the web app's host, such as `preview.example.com` for `hatch.example.com`. The chart refuses one under the app's host or above it.
2. Point a wildcard DNS record, `*.preview.example.com`, at your ingress controller.
3. Get a wildcard certificate for it. With cert-manager that takes a DNS-01 issuer.
4. Set the values:

    ```yaml
    api:
      web:
        previews:
          domain: preview.example.com
          tls:
            secretName: hatch-previews-tls
    ```

The chart adds Ingress `hatch-previews`, with the class and annotations of `hatch-api`. The API carries each request to the workspace over the port it already uses there, 8224, so the workspaces' NetworkPolicy doesn't change.
