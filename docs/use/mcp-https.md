# Connect claude.ai over HTTPS

Clients that can't run `ssh`, such as claude.ai on the web and phone and cloud agent sessions, reach the same MCP tools over HTTPS. They sign in with your organization's OpenID Connect provider, such as Authentik, instead of an SSH key. The tools, ownership rules, quotas, and image allow-list are the same as over SSH. See [The MCP server](mcp.md) for the tools.

The endpoint is off unless your administrator turns it on. See [MCP over HTTPS](../operate/mcp-https.md). This page covers claude.ai. For OpenCode, see [OpenCode over HTTPS](harnesses/opencode.md#from-your-machine-over-https).

## What you need from your administrator

- The endpoint URL, such as `https://hatch.example.com/mcp`.
- The OAuth Client ID and Client Secret for the endpoint.
- Your account at the provider mapped to your `User`. Until it is, every request is refused.

## Add the connector in claude.ai

1. In claude.ai, add a custom connector with the endpoint URL.
2. Under advanced settings, enter the Client ID and Client Secret. Authentik doesn't support dynamic client registration, so claude.ai can't register itself.
3. Connect. claude.ai sends you to the provider's sign-in page, then back.

!!! note "Not tested"
    hatch's end-to-end test signs in with a test issuer, not with claude.ai or Authentik. These steps follow claude.ai's custom connector settings, which weren't driven while writing this page.

## How it knows who you are

The provider signs you in and gives claude.ai a token. claude.ai sends the token with every request. hatch checks the token and acts as the one `User` whose `spec.oidc` names the token's issuer and subject (`sub`). It never uses your email.

<figure markdown="span">
  [![Sequence: the client gets a 401 that points at the protected resource metadata, reads it, signs in at the OpenID Connect provider, and sends the token. The API checks it against the provider's keys and maps its issuer and subject to one User.](../assets/diagrams/mcp-https.svg)](../assets/diagrams/mcp-https.svg)
  <figcaption>The sign-in and token check, step by step.</figcaption>
</figure>

A refused request gets `401 Unauthorized`, whatever the reason: an expired token, the wrong audience, or an account no `User` maps. If your connector stops working, sign in again, then ask your administrator to check your `User`'s `spec.oidc`.

An MCP session idle for 30 minutes ends, and the client must start a new one.

## Workspaces you create this way

Workspaces you create over HTTPS are the same workspaces you reach over SSH. To open a shell in one, you still need an SSH key in your `User`. See [Connect your tools](connect.md).
