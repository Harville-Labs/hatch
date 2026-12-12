# Upgrading

hatch has no releases yet. The chart's `appVersion` is `main`, and every push to `main` that passes CI publishes images tagged `main` and `sha-<commit>`.

## Pin the images

With the default tag `main` and pull policy `IfNotPresent`, a node that already has a `main` image keeps running it. Different nodes can run different builds. Pin a commit instead, and change the pin to upgrade:

```yaml
gateway:
  image:
    tag: sha-<commit>
api:
  image:
    tag: sha-<commit>
```

The idler runs from the gateway image, so `gateway.image.tag` sets both. Use the commit your clone of the chart is at, so the chart and the images match.

## Upgrade the chart

1. Update your clone of the repository to the commit you want.
2. Apply the `User` CRD. Helm installs CRDs from a chart's `crds/` directory but never upgrades them:

    ```sh
    kubectl apply --server-side -f charts/hatch/crds/
    ```

3. Upgrade the release with your values:

    ```sh
    helm upgrade hatch charts/hatch -n hatch -f values.yaml
    ```

    To keep the values the release already has, use `--reuse-values` instead of `-f`.

The gateway, the API, and the idler restart. Open SSH sessions through the gateway end when its pod restarts. Workspaces keep running, and clients reconnect.

!!! note "What ran"
    The end-to-end test runs `helm upgrade hatch charts/hatch -n hatch --reuse-values --set ...` against a live release several times. The CRD step and an upgrade between two published commits weren't run.

## Upgrade workspaces

A chart upgrade doesn't change existing workspaces. Each Sandbox keeps the image and pod template it was created with.

- **The workspace image.** Move a workspace to a new image with `update_workspace`. Its pod restarts and its home volume stays. The image must be in `images.allowed`.
- **The workspace template.** A change to `charts/hatch/files/workspace.yaml` applies only to workspaces the MCP server creates after the upgrade.
- **Workspaces you created with `kubectl`.** Edit their Sandboxes yourself.

## Upgrade agent-sandbox

Upgrade agent-sandbox the same way you installed it, with the new version in the URL. The end-to-end test pins v1.0.14. Read agent-sandbox's release notes first, because hatch depends on its `Sandbox`, `SandboxClaim`, and `SandboxWarmPool` APIs.

## Upgrade sshpiperd

The gateway image pins sshpiperd. The rule that a sleeping workspace wakes only after the client signs rests on sshpiperd v1.6.3's behavior. When the image moves to a new sshpiperd, that behavior must be read from source again. See [Security](../security.md#waking-a-workspace-with-only-a-public-key).
