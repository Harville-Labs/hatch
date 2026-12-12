# Workspace environments

A workspace's root filesystem comes from its image and is reset whenever the pod restarts. Only `/home/hatch` persists. An agent can change its environment two ways.

## In the home directory

Tools installed under `/home/hatch` survive restarts: language toolchains through [mise](https://mise.jdx.dev), `~/.local/bin`, `npm` and `uv` caches. Prefer this for anything that doesn't need root. It takes effect immediately, with no rebuild.

## In the image

System packages and anything outside the home directory go in a workspace image. An agent builds one with the MCP server's `build_image` tool:

1. The agent writes a Dockerfile. Its first stage must start `FROM` the hatch workspace base image, which provides `sshd`, the `hatch` user and the layout the gateway expects. The hatch API rejects any other base before building.
2. `build_image` takes the Dockerfile and an optional build context (a Git URL and path), and starts a build Job in the workspace namespace.
3. The Job runs rootless BuildKit under the same isolation as a workspace (VM runtime, no ServiceAccount token, the same egress rules). It pushes to the registry set in the chart.
4. The tool returns the image reference pinned by digest, along with the build log.
5. The agent calls `update_workspace` with that reference. The pod restarts on the new image with the same home directory.

The Dockerfile can live in the project's repository (for example `.hatch/Dockerfile`), so the environment is versioned with the code. hatch doesn't watch the repository. An agent or a CI job calls `build_image`.

## Registry

hatch pushes built images to any OCI registry. The chart takes the repository prefix (`images.buildRepository`, for example `ghcr.io/example/hatch-workspaces`) and a Secret holding push credentials in Docker config format. The build Job mounts that Secret, and workspaces pull with it. Images are tagged by workspace owner and digest, so builds never overwrite each other.

## Allowed images

A workspace can only run an image from `images.buildRepository` or from the chart's `images.allowed` list. Anything else is refused at `create_workspace` and `update_workspace`.

An image can change anything in its own filesystem, including `sshd`. That doesn't weaken the login, because `sshd` reads its config and keys from files hatch mounts read-only, and the NetworkPolicy lets only the gateway reach port 2222. The gateway has already checked the user's key before it connects.
