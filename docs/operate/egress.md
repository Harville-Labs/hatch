# Limit egress

By default every workspace reaches the whole internet. With `egress.enabled`, hatch runs a small outbound proxy, `hatch-egress`, and does two things more:

- **Allow lists.** A workspace given a list of domains reaches those and nothing else.
- **Secrets the workspace never holds.** The proxy adds a credential, such as an API key, to requests to one host. The agent can use the key, and can't read it.

It is off by default. Off, the chart renders nothing of it.

## How it works

- **The network enforces it.** The NetworkPolicy `hatch-workspaces-limited` lets a limited workspace reach only the proxy and the gateway. The proxy variables in its environment are a convenience: a program that ignores them reaches nothing.
- **A limited workspace has no DNS.** The proxy resolves names, after it has checked them against the list, so a DNS query can't carry data out. A lookup in the workspace fails at once.
- **The proxy knows who calls by address.** It asks Kubernetes which one running workspace pod has the connection's source IP, and reads the allow list from that pod's Sandbox. No match, or more than one, is refused, and so is every request while Kubernetes can't be asked. The workspace sends no name or password that it could leak or fake.
- **The proxy checks each host twice.** The name must be on the list. The address it dials, after resolving, must be public: private, loopback, link-local, metadata and `isolation.deniedCIDRs` addresses are refused, whatever the name's DNS says. For HTTPS, the server name in the TLS handshake must be the host the tunnel was opened for.
- **Only hosts with a secret are decrypted.** For those, the proxy ends TLS with a certificate from your install's own CA, sets the header, and opens a new TLS connection whose certificate it verifies. Traffic to every other host passes through still encrypted.

Network plugins let a new pod out until they learn of it, so a limited workspace starts with an init container, `egress-gate`. It waits until the Kubernetes API stops answering, and no other container of the pod, the Docker daemon included, starts before it ends. If that takes over a minute, it fails and tries again: the workspace doesn't start, and the log of `egress-gate` says the NetworkPolicy isn't enforced. The gate runs in the workspace's own image, which must have `bash` and `timeout`.

## Turn it on

1. Make the proxy's CA, from a clone of the release you run. It writes the key to Secret `hatch-egress-ca`, which only the proxy mounts, and the certificate to ConfigMap `hatch-egress-ca`, which workspaces mount:

    ```sh
    scripts/create-egress-ca.sh hatch
    ```

2. Set the values and upgrade the chart:

    ```yaml
    egress:
      enabled: true
      default: [github.com, "*.githubusercontent.com", registry.npmjs.org]
    ```

`default` is the allow list of each new workspace created without one. Leave it empty to limit only the workspaces that ask for it. Users set a list of their own, or lift the default, with [`egress`](../use/egress.md).

Check that your source addresses are real. The proxy must see each pod's own IP, so a service mesh or a network plugin that rewrites the source of traffic between pods makes it refuse everyone.

## Hold everyone to a ceiling

`default` is where a workspace starts, and its owner may change it. `ceiling` is what no workspace may pass:

```yaml
egress:
  enabled: true
  ceiling: [github.com, "*.example.com"]
```

- A list with a domain outside the ceiling is refused, and so is `unlimited`. The proxy checks the ceiling again on every request, so lowering it holds older lists too.
- A workspace created without a list gets `default`, or the whole ceiling when `default` is empty.
- The NetworkPolicy holds every workspace pod, not only those with a list. A workspace made before the ceiling, or applied by hand, reaches only the gateway and the proxy, and isn't set up to use the proxy. It has no `egress-gate` either, so its containers may reach out for a moment at each start. Set its `egress` once with `update_workspace`. One from a warm pool can't be updated, so it stays without internet.
- The chart refuses a ceiling together with `images.buildRepository`: image builds reach the internet without the proxy, and a workspace could send data out through one.

hatch's own helper Jobs, for sign-ins and model server checks, run fixed programs and keep their direct internet access.

## Add a secret

Each key of Secret `hatch-egress-secrets` is one entry. This one gives every workspace of the User `ada` a key for `api.example.com`:

```yaml
host: api.example.com
header: Authorization
value: Bearer sk-example
users: [ada]
```

| Field | Meaning |
|---|---|
| `host` | One exact host. No wildcard. |
| `port` | The host's HTTPS port. Default `443`. |
| `header` | The request header to set. Any copy the workspace sends is removed first. |
| `value` | The header's whole value, `Bearer ` included when the API wants it. |
| `users` | The Users whose workspaces may use it. |
| `workspaces` | Optional. Only these of the Users' workspaces. |

Save the entry to a file and create the Secret from it:

```sh
kubectl -n hatch create secret generic hatch-egress-secrets --from-file=example=entry.yaml
```

Add, change or remove entries with `kubectl edit` or by applying the Secret again. The proxy picks a change up when the kubelet refreshes the mount, within about a minute. It skips an entry it can't read and logs the entry's name and what is wrong, never its contents:

```sh
kubectl -n hatch logs deploy/hatch-egress | grep hatch-egress-secrets
```

A secret works only from a workspace with an allow list that covers its host, over HTTPS. A plain `http://` request never gets one. Neither does a request that follows a redirect to another host. The hatch API, its web app and its MCP server have no way to see, add or change these secrets.

In the workspace, call the API as usual. When a tool insists on a key, give it any value:

```sh
OPENAI_API_KEY=unused my-agent
```

## Reach a private host

The proxy refuses private addresses. To let limited workspaces reach a server inside your network, such as a model server or a Git server, list its exact host and port. It still has to be on the workspace's allow list:

```yaml
egress:
  internalHosts: ["vllm.models.svc.cluster.local:8000", "git.corp.example:443"]
  trustedCAConfigMap: corp-ca
```

`trustedCAConfigMap` names a ConfigMap in the release namespace whose keys are PEM certificates. The proxy trusts them, besides the public CAs, for the hosts it adds secrets to. `isolation.modelEndpoints` opens direct paths that limited workspaces don't get, so list a model server here too.

## Change or remove it

- **The proxy's or gateway's Service gets a new address**, for example after `helm uninstall` and `helm install`: limited workspaces hold the old one. Set each one's `egress` again.
- **Replace the CA**: delete Secret and ConfigMap `hatch-egress-ca`, run the script again, and restart `deploy/hatch-egress`. Each limited workspace trusts the new CA after its next start. The certificate lasts 10 years.
- **Turn it off**: set `egress: {"unlimited": true}` on each limited workspace first. With the chart's `egress.enabled` back at `false`, the ordinary NetworkPolicy opens the internet to all of them, and those still set up for the proxy have no DNS until you do.

## When a request is refused

The client gets status 403 and one line saying why. `curl` hides that line for a refused tunnel; `curl -v` shows it in the `X-Hatch-Egress` header. The proxy logs every refusal with the workspace, its owner, the host and the reason:

```sh
kubectl -n hatch logs deploy/hatch-egress | grep refused
```

It logs at most 60 failures a minute from one workspace, and says so on the last line; the metric counts them all.

To find the domains a tool needs, run it in a limited workspace and read that log.

## What it doesn't stop

An allow list narrows where data can go. It doesn't make the listed places safe:

- **A listed host can receive anything.** A workspace that may reach `github.com` can push your code to anyone's repository there. List the narrowest hosts you can, and avoid wildcards over domains where others can host content.
- **The proxy can't see inside a tunnel.** It checks the TLS server name, and a content network that serves many sites on one address may route a request inside by its `Host` header (domain fronting). An encrypted server name (ECH) hides the real one behind the listed one. Neither applies to a host with a secret, whose requests the proxy reads.
- **A host that repeats request headers in its answer shows the secret.** So does one that lets the credential make another credential. Use a key with the fewest rights, and don't give a secret for an echo service.
- **A secret can be used, just not read.** The agent can do whatever the key allows on that host.
- **Whoever can send packets with another pod's address** is taken for that pod. An ordinary workspace can't: it has no raw sockets. A workspace with `docker` is root in its VM, so your network plugin must drop packets with a forged source, as Calico and Cilium do by default.
- **The User's own keys and tokens get around it.** The gateway stays reachable, so an agent holding one of its User's SSH keys can log in to another workspace. If you allow hatch's public host, an API token can change the workspace. Keep both out of limited workspaces.
- **Shared logins are a way between workspaces.** With `logins.enabled`, a limited workspace can write to the login volume that its owner's other workspaces read.
- **The proxy itself is trusted.** Whoever controls it, or can read Secrets in the namespace, has the secrets and can read the traffic of the hosts that have one. Its own egress has no NetworkPolicy; its address check is what keeps it off the cluster.

It also has limits you may run into:

- `egress.default` doesn't reach workspaces from a warm pool (`request_workspace`). Without a ceiling they have the whole internet.
- Only HTTP and HTTPS go through, on `egress.ports`. Use Git over HTTPS; Git over SSH doesn't work.
- Hosts with a secret speak HTTP/1.1 only, so a gRPC client fails there. WebSockets work.
- A program must honor `HTTPS_PROXY`. curl, Git, Python, Go, npm and Node.js 24 or later do. Java needs its own proxy settings.
- A program with its own list of CAs rejects the proxy's certificate on hosts with a secret. hatch sets `SSL_CERT_FILE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `REQUESTS_CA_BUNDLE`, `AWS_CA_BUNDLE` and `NODE_EXTRA_CA_CERTS`; for others, the bundle is at `~/.local/state/hatch/egress-ca.crt`.
- In a workspace with Docker, the daemon pulls images through the proxy. Containers you run get no proxy settings unless you pass them, for example with `docker run -e HTTPS_PROXY`.
- One workspace gets at most 128 connections at a time, all of one User's workspaces 256, and a proxy pod 1024. One User gets 64 unfinished TLS handshakes at once, and a pod 256; past that a tunnel is answered 503. Raise `egress.replicas` for more.
- The proxy opens a new connection to the host for each request it reads, so no two requests, of one workspace or two, share one. Hosts with a secret answer a little slower for it.
- The workspace image must be from this release or later. On an older one the network limit holds, and SSH sessions lack the proxy variables.

The end-to-end test proves the main claims on kind with `prove_egress` in `test/e2e/egress.sh`.
