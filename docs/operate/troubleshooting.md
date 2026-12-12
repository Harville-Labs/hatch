# Troubleshooting

## Read the logs

SSH clients see only `Permission denied` when the gateway refuses a login. The reason is on the cluster side:

```sh
kubectl -n hatch logs deploy/hatch-gateway --tail=50
kubectl -n hatch logs deploy/hatch-api --tail=50
kubectl -n hatch logs deploy/hatch-idler --tail=50
kubectl -n hatch get sandbox,pod,pvc -o wide
```

The end-to-end test prints these when it fails. Set `logging.level=debug` for more, and `logging.format=json` to feed the logs to a log store. The [dashboard](monitoring.md#the-dashboard) shows refused logins by reason, which tells you which check below failed without reading a log.

## `Permission denied` on `ssh <workspace>@<gateway>`

Check each condition the gateway requires, in order:

| Check | Fix |
|---|---|
| The Sandbox exists in the release namespace. | The username is the Sandbox's name. Check for a typo. |
| It is labeled `hatch.harville.dev/workspace=true`. | Add the label to the Sandbox and to `spec.podTemplate.metadata.labels`. |
| Its `hatch.harville.dev/owner` label names a User. | Set the label to a User's name, or create the User. |
| The owner's `spec.sshKeys` holds the key the client offers. | Add the public key. Run `ssh -v` to see which keys the client offers. |
| The workspace hasn't passed its ttl. | An expired workspace refuses logins. |
| The workspace's host key matches its pin. | See [A workspace's host key changed](#a-workspaces-host-key-changed). |

## A sleeping workspace doesn't wake

The client probably offers more than one key. It reaches running workspaces but never wakes a sleeping one. Set `IdentitiesOnly yes` and one `IdentityFile`. See [Connect your tools](../use/connect.md#why-identitiesonly-yes-matters).

To confirm, wake the workspace another way and connect again:

```sh
kubectl -n hatch patch sandbox dev --type=merge -p '{"spec":{"operatingMode":"Running"}}'
```

## A wake times out

The gateway waits `HATCH_WAKE_TIMEOUT`, 90 seconds, for the pod to become ready. Look at the pod's events for a slow image pull, an unschedulable pod, or a volume that can't attach:

```sh
kubectl -n hatch describe pod dev
```

The workspace keeps starting after the login gives up. Connect again once it's ready.

## A workspace's host key changed

The gateway refuses a workspace whose host key differs from the one pinned in its `hatch.harville.dev/host-key` annotation. That happens when the key file in `/home/hatch/.local/state/hatch/` was deleted, or the home volume was replaced. If you expect the change, delete the pin, and the next login pins the new key:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/host-key-
```

If you don't expect it, find out what replaced the volume before you delete the pin.

## The gateway pod is stuck in `ContainerCreating`

The key Secrets are missing. Create them:

```sh
scripts/create-keys.sh hatch
```

## The chart won't render

| Error | Fix |
|---|---|
| `isolation.runtimeClassName is empty, so workspaces would share the node's kernel under runc` | Set `isolation.runtimeClassName` to your VM RuntimeClass, or set `isolation.allowRunc=true` on a test cluster. |
| `images.allowed must list at least one image` | List at least one image or repository. |
| `images.pushSecret must name a Secret that can push to images.buildRepository` | Set `images.pushSecret` with `images.buildRepository`, or leave both empty. |

## A workspace pod never starts

Admission refused it. The Sandbox's events say which rule:

```sh
kubectl -n hatch get events --field-selector involvedObject.name=dev
```

| Message starts with | Fix |
|---|---|
| `A workspace pod must not mount a ServiceAccount token` | Set `automountServiceAccountToken: false`. |
| `A workspace pod must set runtimeClassName` | Set `runtimeClassName` to the chart's `isolation.runtimeClassName`. |
| `A privileged container needs runtimeClassName` | A Docker workspace needs the VM runtime. |
| `Privileged containers are refused` | The chart runs with `isolation.allowRunc`, so Docker workspaces can't start. |
| `Pods in the workspace namespace must not use hostNetwork` | Remove `hostNetwork`, `hostPID`, and `hostIPC`. |
| `Pods in the workspace namespace must not mount hostPath volumes` | Remove the `hostPath` volume. |

A Pod Security admission error instead means the namespace enforces `baseline` or `restricted`. See [Prerequisites](prerequisites.md#pod-security-admission).

A Docker workspace whose pod stays `Pending` may be waiting on its `docker-<name>` claim. If `kubectl -n hatch describe pvc docker-dev` reports `does not support block volume provisioning`, the default StorageClass can't make the block volume the daemon needs. See [Prerequisites](prerequisites.md#a-vm-runtime).

## sshd refuses every key in a workspace you wrote yourself

The workspace must mount `authorized_keys` by `subPath`, as the examples do. Under `fsGroup`, a whole Secret volume's directory is group-writable, and sshd's `StrictModes` then refuses every key.

## MCP tool errors

| Error | Meaning |
|---|---|
| `no workspace with that name` | The workspace doesn't exist, or another User owns it. |
| `over quota: ...` | The change raises a total past the User's quota. See [Users and quotas](users.md#quotas). |
| `image is not in the chart's images.allowed list or one of your own builds pinned by digest` | Add the image to `images.allowed`, or use your build by digest. |
| `the name is taken; pick another` | A Sandbox with that name exists, possibly another User's. |
| `key is listed by more than one User` | Remove the key from all but one User. |
| `image builds are off` | Set `images.buildRepository` and `images.pushSecret`. |
| `you have a build running already` | Wait for it with `build_status`. |
| `the warm pool gave no workspace in time; it may be empty` | The pool has no ready workspace. Raise its `replicas`, or wait. |
| `the workspace's pod didn't stop in time to restart with the change` | The change is saved and the workspace is suspended. Call `wake_workspace`. |

## Every MCP request over HTTPS gets 401

Every refused token gets the same `401`. `hatch_api_http_token_refusals_total` counts them as `invalid` or `unmapped`, and at `logging.level=debug` the API logs each reason, never the token. Check in this order:

- The token's `iss` claim equals `api.http.issuer` exactly, trailing slash included.
- The token's `aud` claim holds `api.http.audience`.
- The token hasn't expired.
- Exactly one User's `spec.oidc` holds that issuer and the token's `sub`.
- The provider signs tokens with a key it publishes, such as Authentik's **Signing Key**, not with the client secret.

## A workspace never goes to sleep

Something in it is still running, such as a `tmux` server, a `nohup` job, or an editor's server. See [what counts as busy](../use/sleep-and-wake.md#what-counts-as-busy). Other causes:

- The Sandbox sets `hatch.harville.dev/idle-timeout` to `0` or `never`.
- The workspace's image doesn't serve the activity report on port 8222, for example a built image that replaced the entrypoint.
- `idler.enabled` is `false`.

## Prometheus doesn't scrape hatch

- `kubectl get podmonitor,prometheusrule -A | grep hatch` finds nothing: set `metrics.podMonitor.enabled`, and the labels your Prometheus selects by in `metrics.podMonitor.labels`.
- The targets show as down with a timeout: Prometheus runs outside `metrics.networkPolicy.namespace`. Set it to Prometheus's namespace.
- `hatch_inventory_up` is 0: the API couldn't list Users, Sandboxes or Jobs. Its log says why.

## A pod restarts or stays unready

The gateway is ready only while sshpiperd accepts connections on port 2222, so an unready gateway with a running plugin means sshpiperd isn't listening. The idler's liveness check fails when no round finished within three intervals plus a minute, so a restarting idler means its rounds hang, usually on the Kubernetes API. Ask a pod directly:

```sh
kubectl -n hatch port-forward deploy/hatch-gateway 9090 &
curl -s localhost:9090/readyz
```

## A workspace can reach something it shouldn't

Check that your network plugin enforces NetworkPolicy, and that `isolation.deniedCIDRs` covers your cluster's pod, Service, and node ranges. Then run the end-to-end test's checks against a kind cluster to compare: `test/e2e/run.sh`.
