# MCP over HTTPS

The hatch API can serve the MCP tools over the MCP [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#streamable-http) transport with OAuth, for clients that can't run `ssh`, such as claude.ai. It's off by default. It calls the same tool code as the SSH transport, so ownership, quotas, and the image allow-list work the same. [Security](../security.md#the-https-endpoints-tokens) describes the token checks.

hatch is an OAuth resource server only. It issues no tokens. An OpenID Connect provider signs users in and issues the tokens.

## Turn it on

You need an issuer URL, an audience, and a public host name:

```sh
helm upgrade hatch charts/hatch -n hatch --reuse-values \
  --set api.http.enabled=true \
  --set api.http.issuer=https://auth.example.com/application/o/hatch/ \
  --set api.http.audience=<client-id> \
  --set api.http.ingress.className=<class> --set api.http.ingress.host=hatch.example.com
```

The chart then:

- Starts the API's HTTP server on `api.http.port`, 8080 by default, and adds port 80, named `http`, to Service `hatch-api`.
- Makes Ingress `hatch-api` for `/mcp` and `/.well-known/oauth-protected-resource` on `api.http.ingress.host`, with TLS. With no `tls.secretName`, the ingress controller serves its default certificate.

The chart refuses to render with the endpoint on and no issuer, no audience, or no host. Without the chart's Ingress, set `api.http.ingress.enabled=false` and `api.http.url` to the endpoint's public URL. Every value is in the [values reference](values.md#mcp-over-https).

Don't put an authenticating proxy, such as a ForwardAuth middleware, in front of the endpoint. MCP clients send a bearer token and can't complete a browser login.

!!! note "What the end-to-end test runs"
    `test/e2e/http.sh` turns the endpoint on against a test issuer in the cluster, with `api.http.ingress.enabled=false` and `api.http.url` set to a port-forward, over plain HTTP. The Ingress, TLS, and the command above weren't run.

## Map each person to a User

Add the person's issuer and subject to their `User`:

```yaml
spec:
  oidc:
    issuer: https://auth.example.com/application/o/hatch/
    subject: 6f1c0d2e-3b4a-4c5d-8e9f-0a1b2c3d4e5f
```

`issuer` must match the token's `iss` claim exactly, and the CRD requires an `http://` or `https://` URL. `subject` is the person's `sub` claim at that issuer. hatch maps the subject, not the email: a provider never reassigns a subject, while an email can change hands, and access tokens often carry no verified email.

hatch refuses an identity that no User maps, or that two Users map. A User without `spec.oidc` reaches the API over SSH only.

## Set up Authentik

1. Create an **OAuth2/OpenID Provider**.
    - Set **Client type** to Confidential.
    - Add the redirect URI of each client. For claude.ai, that's `https://claude.ai/api/mcp/auth_callback`.
    - Pick a **Signing Key**, so tokens are signed with RS256 rather than with the client secret, which hatch doesn't have.
    - Set **Subject mode** to *Based on the User's UUID*, so each subject is a UUID that you can read on the user's page in Authentik.
2. Create an **Application** with slug `hatch` that uses the provider. The issuer is `https://<authentik>/application/o/hatch/`, and the audience is the provider's Client ID.
3. Turn the endpoint on with that issuer and audience, as above.
4. Set each User's `spec.oidc` to the issuer and the person's UUID.
5. Give users the endpoint URL, the Client ID, and the Client Secret. See [Connect claude.ai over HTTPS](../use/mcp-https.md).

The same provider signs people in to the [web app](web.md), which needs one more redirect URI.

!!! warning "Not tested against Authentik"
    The end-to-end test uses a test issuer, not Authentik or claude.ai. Two details are untested: the claude.ai redirect URI above, and whether Authentik's access tokens carry the Client ID in their `aud` claim. If every request gets 401, decode a token and compare its `iss` with `api.http.issuer` and its `aud` with `api.http.audience`. The API logs why it refused a token only at debug level, and it prints only info and above, with no setting to change that, so the reason isn't in `kubectl logs`.

## Check it

The protected resource metadata is public. It names the endpoint and the issuer:

```sh
curl -s https://hatch.example.com/.well-known/oauth-protected-resource/mcp
```

A request without a token gets `401` with `WWW-Authenticate: Bearer resource_metadata="https://hatch.example.com/.well-known/oauth-protected-resource/mcp"`. The end-to-end test runs both checks against its port-forward.
