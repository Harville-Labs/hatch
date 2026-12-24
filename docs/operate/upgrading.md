# Upgrading

Each release has a tag such as `v0.1.0`, images tagged with it, and a chart at `oci://ghcr.io/harville-labs/charts/hatch` whose version is the release without the `v`. The chart pins every hatch image, the workspace template's included, to its release. The [changelog](https://github.com/Harville-Labs/hatch/blob/main/CHANGELOG.md) and the [releases page](https://github.com/Harville-Labs/hatch/releases) list what changed, and mark each breaking change.

## Release candidates

Before a release, a candidate such as `v0.1.0-rc.1` is tagged and published the same way, as a pre-release: images tagged `v0.1.0-rc.1` and chart version `0.1.0-rc.1`. Helm and Flux skip pre-releases unless asked. `helm install --version 0.1.0-rc.1` picks one by name, and a semver range takes candidates when its lower bound has a pre-release part, such as `>=0.1.0-0 <0.2.0`. The final release then supersedes its candidates in that range. A tag's CI runs every check, the smoke test and the end-to-end test on the tagged commit, and publishes nothing unless all of them pass.

## Upgrade the chart

1. Check out the release you upgrade to in your clone of the repository, such as `git checkout v0.1.0`.
2. Read `CHANGELOG.md` for every version between yours and the new one. Do what each **Breaking** entry says before you continue.
3. Apply the `User` CRD. Helm installs CRDs from a chart's `crds/` directory but never upgrades them, so `helm upgrade` alone leaves the old schema in place:

    ```sh
    kubectl apply --server-side --force-conflicts -f charts/hatch/crds/
    ```

    `--force-conflicts` is needed because Helm, which created the CRD, still owns its fields. Without it, the first apply fails with `conflict with "helm": .spec.versions`.

4. Upgrade the release with your values:

    ```sh
    helm upgrade hatch oci://ghcr.io/harville-labs/charts/hatch --version 0.1.0 -n hatch -f values.yaml
    ```

    To keep the values the release already has, use `--reuse-values` instead of `-f`.

The gateway, the API, and the idler restart. Open SSH sessions through the gateway end when its pod restarts. Workspaces keep running, and clients reconnect.

Apply the CRD before the chart. Under the old CRD, the API server drops fields it doesn't know from Users, so the new gateway and API would see those fields empty.

## Run an unreleased commit

CI publishes images only for a release tag. The tag `latest` names the newest release that isn't a pre-release, and the chart in a clone has `appVersion` `latest`. To run a commit between releases, build its images and push them to a registry your nodes can pull from:

```sh
export REGISTRY=registry.example.com/hatch TAGS=$(git rev-parse --short HEAD)
PLATFORMS=linux/amd64 docker buildx bake --push
```

Then point the chart in the same clone at them:

```yaml
gateway:
  image:
    repository: registry.example.com/hatch/gateway
    tag: <commit>
api:
  image:
    repository: registry.example.com/hatch/api
    tag: <commit>
images:
  allowed: [registry.example.com/hatch/workspace]
```

The idler runs from the gateway image, so `gateway.image` sets both. In the clone's `charts/hatch/files/workspace.yaml`, name your workspace, Docker and desktop images too, then run `helm upgrade hatch charts/hatch` from the clone in step 4.

## CRD compatibility

The `User` CRD is `hatch.harville.dev/v1alpha1`. Until hatch reaches 1.0:

- A minor release may make a breaking change to the CRD: rename or remove a field, add a required field, or tighten validation.
- Every breaking change is listed in `CHANGELOG.md` under **Changed**, starting with **Breaking:**, with what to change in your Users.
- hatch serves one version of the CRD and has no conversion webhook. When a field changes, you edit your Users yourself.
- A patch release never breaks the CRD, the chart's values, or the MCP tools.

## Check that the new CRD is served

This check proves the steps above on a kind cluster that it deletes at the end. It installs the chart from `main`, adds a field to a copy of the CRD, and upgrades to the copy. Run it from the repository root, with Docker, kind, kubectl, and helm:

```sh
kind create cluster --name hatch-upgrade-check
kubectl create namespace hatch
helm install hatch charts/hatch -n hatch \
	--set isolation.runtimeClassName= --set isolation.allowRunc=true

next=$(mktemp -d)
cp -R charts/hatch "$next/hatch"
perl -pi -e 's/^(\s+)oidc:$/$1displayName:\n$1  type: string\n$&/' \
	"$next/hatch/crds/hatch.harville.dev_users.yaml"

helm upgrade hatch "$next/hatch" -n hatch --reuse-values
kubectl get crd users.hatch.harville.dev \
	-o jsonpath='{.spec.versions[0].schema.openAPIV3Schema.properties.spec.properties}' |
	grep -c displayName

kubectl apply --server-side --force-conflicts -f "$next/hatch/crds/"
helm upgrade hatch "$next/hatch" -n hatch --reuse-values
kubectl explain user.spec.displayName --cache-dir "$next/cache"

kind delete cluster --name hatch-upgrade-check
```

The `grep -c` prints `0`: `helm upgrade` left the CRD without the field. After the apply, `kubectl explain` prints `FIELD: displayName <string>`. It reads the API's schema into a new `--cache-dir`, because kubectl can otherwise answer from a cache made before the CRD changed.

!!! note "What ran"
    The check above ran as written on kind v0.33.0, with the chart at the commit that added this section. Without `--force-conflicts`, the apply failed with the conflict shown in step 3. The end-to-end test runs `helm upgrade hatch charts/hatch -n hatch --reuse-values --set ...` against a live release several times. An upgrade from the OCI chart and between two published releases hasn't run.

## Upgrade workspaces

A workspace either follows hatch's default images or keeps the image it was given. Its Sandbox's `hatch.harville.dev/image-policy` annotation says which: `default` or `pinned`.

- **Following the default.** A workspace created without an image, or updated with `image: "default"`, follows. Its workspace container and its Docker and desktop sidecars run the images in the chart's workspace template, which a release pins to its tag. After an upgrade, the API saves the new images into each such Sandbox within a minute of starting, and again every 5 minutes. A sleeping workspace starts on them when it wakes. A running one restarts onto them once nothing has used it for `idler.updateAfter`, `15m` by default: no SSH session, no other process such as a `tmux` session, no Remote Control harness someone drives, and no running agent task. The idler suspends it, waits for the pod to stop, and starts it again, so its home volume stays. A workspace in use is never restarted. Set `idler.updateAfter` to `never` to leave running workspaces until their next start. `get_workspace` reports `updatePending` while the pod runs older images.
- **Pinned.** A workspace given an image keeps it, and so do its sidecars. Move it with `update_workspace`, to another image or to `default`. Its pod restarts and its home volume stays. The image must be in `images.allowed`.
- **Workspaces from before the policy.** The API records the policy of each workspace without one. A workspace whose image is exactly a release of the template's image, such as `ghcr.io/harville-labs/hatch/workspace:v0.1.4`, follows the default: hatch gave it that image when it was created without one. Any other image, `latest` and `sha-` builds included, stays pinned.
- **Warm pool workspaces** run their pool's template and never follow.
- **The rest of the workspace template.** A change to `charts/hatch/files/workspace.yaml` other than its images applies only to workspaces created after the upgrade.
- **Workspaces you created with `kubectl`.** Edit their Sandboxes yourself.

## Upgrade agent-sandbox

Upgrade agent-sandbox the same way you installed it, with the new version in the URL. The end-to-end test pins v1.0.14. Read agent-sandbox's release notes first, because hatch depends on its `Sandbox`, `SandboxClaim`, and `SandboxWarmPool` APIs.

## Upgrade sshpiperd

The gateway image pins sshpiperd. The rule that a sleeping workspace wakes only after the client signs rests on sshpiperd v1.6.3's behavior. When the image moves to a new sshpiperd, that behavior must be read from source again. See [Security](../security.md#waking-a-workspace-with-only-a-public-key).
