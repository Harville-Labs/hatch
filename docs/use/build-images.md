# Build an environment image

A workspace runs as the `hatch` user, with no root and no `sudo`, and its root filesystem resets when its pod restarts. Only `/home/hatch` persists. To add system packages, build your own image with the `build_image` tool, then move a workspace to it with `update_workspace`. The workspace keeps its home volume.

Builds are off until your administrator sets `images.buildRepository` and `images.pushSecret`. With builds off, `build_image` says so.

## 1. Write a Dockerfile on the base image

The stage you build must start `FROM` a tag or digest of the chart's `images.buildBase`, `ghcr.io/harville-labs/hatch/workspace` by default. Earlier stages may use any image, as long as the chain of `FROM`s ends at the base.

```dockerfile
FROM ghcr.io/harville-labs/hatch/workspace:latest
USER root
RUN apt-get update \
 && apt-get install -y --no-install-recommends ripgrep python3 \
 && rm -rf /var/lib/apt/lists/*
USER 1000:1000
```

`build_image` refuses a Dockerfile:

- Whose last stage doesn't build on the base.
- Whose `FROM` uses a variable such as `FROM $BASE`.
- That has a `# syntax=` directive.
- That is larger than 64 KiB.

## 2. Build it

Pass the Dockerfile's text as `dockerfile`:

```json
{"dockerfile": "FROM ghcr.io/harville-labs/hatch/workspace:latest\nUSER root\nRUN apt-get update && apt-get install -y --no-install-recommends ripgrep\nUSER 1000:1000\n"}
```

To `COPY` files, add a Git repository as the build context:

```json
{
  "dockerfile": "FROM ghcr.io/harville-labs/hatch/workspace:latest\nCOPY tools/ /opt/tools/\n",
  "context": {"url": "https://github.com/example/app.git", "ref": "main", "path": "docker"}
}
```

`url` must be an `https` Git URL without credentials, a query, or a fragment. `ref` is a branch, tag, or commit, and the default branch when empty. `path` is a directory in the repository, and its root when empty. The build pod clones the repository itself, so it must be public.

## 3. Wait for it

`build_image` waits up to the chart's `builds.wait`, 50 seconds by default. A build still running then is reported as `running`. Call `build_status` with its name to wait again:

```json
{"build": "<name from build_image>"}
```

A finished build reports `succeeded` or `failed`, with the end of its log. You can read a finished build for an hour.

## 4. Use the image

A succeeded build reports `image`, pinned by digest, such as `registry.example.com/hatch-workspaces/ada@sha256:...`. Pass it to `update_workspace` to restart a workspace on it, or to `create_workspace`:

```json
{"name": "dev", "image": "registry.example.com/hatch-workspaces/ada@sha256:..."}
```

Use the digest. The same image by tag is refused.

## Rules

- **One build at a time.** Each User runs one build at a time. A second `build_image` while one runs is refused.
- **Your builds are yours.** Builds go to `<images.buildRepository>/<your User>`. Only you can run them, and only by digest. Another User can't run your build, even with the same Dockerfile.
- **Builds don't count against your quota.** Each build pod has fixed CPU, memory, and disk limits, and a 30-minute deadline.
- **Builds are isolated like workspaces.** A build pod reaches the internet but not the cluster, has no Kubernetes credentials, and runs under the cluster's VM runtime. Dockerfile `RUN` steps never see the registry credentials. [Isolation](../operate/isolation.md#image-builds) has the details.

## What the base check doesn't do

The check follows the chain of `FROM`s only. It doesn't limit what your Dockerfile does after the `FROM`. A `RUN` step or a `COPY --from` another image can replace sshd, its config, or the activity reporter. If you replace the activity reporter or stop it from answering on port 8222, the workspace never sleeps for idleness.
