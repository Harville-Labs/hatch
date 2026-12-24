# renovate: datasource=github-releases depName=cli/cli extractVersion=^v(?<version>.+)$
ARG GH_VERSION=2.107.0
# renovate: datasource=gitlab-releases depName=gitlab-org/cli extractVersion=^v(?<version>.+)$
ARG GLAB_VERSION=1.139.0

FROM scratch AS gh-amd64
ARG GH_VERSION
ADD --checksum=sha256:3ff57ee1d323cf8ccb836f8fa4e59b9490aec0ebf596478e90f2ddd796bbb270 https://github.com/cli/cli/releases/download/v${GH_VERSION}/gh_${GH_VERSION}_linux_amd64.tar.gz /gh.tar.gz

FROM scratch AS gh-arm64
ARG GH_VERSION
ADD --checksum=sha256:2aa49071b5cc4665ae6f3af7d513f874fa9a648daf0aa4107f0630444ffbca1f https://github.com/cli/cli/releases/download/v${GH_VERSION}/gh_${GH_VERSION}_linux_arm64.tar.gz /gh.tar.gz

FROM scratch AS glab-amd64
ARG GLAB_VERSION
ADD --checksum=sha256:29450bcad663009f2d8ba8cd22ecf0898ab57b78e73ec4761bdf3d957665c0ba https://gitlab.com/gitlab-org/cli/-/releases/v${GLAB_VERSION}/downloads/glab_${GLAB_VERSION}_linux_amd64.tar.gz /glab.tar.gz

FROM scratch AS glab-arm64
ARG GLAB_VERSION
ADD --checksum=sha256:6c280a43a65e65ea7fa61a3007dcf80a62815f9dc14b55f03991a33f70324c6e https://gitlab.com/gitlab-org/cli/-/releases/v${GLAB_VERSION}/downloads/glab_${GLAB_VERSION}_linux_arm64.tar.gz /glab.tar.gz

FROM gh-${TARGETARCH} AS gh
FROM glab-${TARGETARCH} AS glab

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY crew/go.mod crew/go.sum ./crew/
RUN go mod download
COPY cmd/hatch-activity ./cmd/hatch-activity
COPY internal/activity ./internal/activity
COPY internal/command ./internal/command
COPY internal/idle ./internal/idle
COPY cmd/hatch-computer ./cmd/hatch-computer
COPY internal/computer ./internal/computer
COPY internal/screen ./internal/screen
COPY cmd/hatch-login ./cmd/hatch-login
COPY internal/login ./internal/login
COPY internal/tunnel ./internal/tunnel
COPY crew ./crew
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/hatch-activity ./cmd/hatch-computer ./cmd/hatch-login \
    && cd crew && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/crew ./cmd/crew

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
    org.opencontainers.image.licenses=Apache-2.0
RUN apt-get update \
    && apt-get install -y --no-install-recommends openssh-server git curl ca-certificates bash tar procps tini \
        python3 tmux ripgrep fd-find jq unzip build-essential less nano xdg-utils \
        xdotool x11-utils xterm \
    && rm -rf /var/lib/apt/lists/* /etc/ssh/ssh_host_* \
    && ln -s /usr/bin/fdfind /usr/local/bin/fd \
    && sed -i '1i . /etc/profile.d/hatch.sh' /etc/bash.bashrc \
    && echo 'Include /etc/hatch/mcp/*.conf' >/etc/ssh/ssh_config.d/hatch-mcp.conf \
    && useradd --uid 1000 --user-group --create-home --home-dir /home/hatch --shell /bin/bash hatch \
    && usermod --password '*' hatch \
    && mkdir -p /run/sshd
COPY --from=docker:29.10.2-cli@sha256:04cbc2724f4e80bad1647a05ba727c85e1dc6f48a75022438d5865a593109798 /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker:29.10.2-cli@sha256:04cbc2724f4e80bad1647a05ba727c85e1dc6f48a75022438d5865a593109798 /usr/local/libexec/docker/cli-plugins /usr/local/libexec/docker/cli-plugins
COPY --from=node:26.15.0-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818 /usr/local/bin/node /usr/local/bin/node
COPY --from=node:26.15.0-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818 /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
    && echo 'prefix=${HOME}/.local' >/usr/local/lib/node_modules/npm/npmrc
COPY --from=ghcr.io/astral-sh/uv:0.13.15@sha256:9e1afff0fa28872489c48436636abdb8b81f1a7cb4ad2052e73cb28b834f0027 /uv /uvx /usr/local/bin/
RUN --mount=from=gh,target=/mnt/gh --mount=from=glab,target=/mnt/glab \
        tar -xzf /mnt/gh/gh.tar.gz -C /usr/local/bin --strip-components=2 --wildcards '*/bin/gh' \
    && tar -xzf /mnt/glab/glab.tar.gz -C /usr/local/bin --strip-components=1 bin/glab
COPY --chmod=0644 images/workspace/gitconfig /etc/gitconfig
COPY --chmod=0644 images/workspace/profile.sh /etc/profile.d/hatch.sh
COPY --from=build /out/hatch-activity /out/hatch-computer /out/hatch-login /out/crew /usr/local/bin/
COPY --chmod=0755 images/workspace/start.sh /usr/local/bin/hatch-workspace-start
COPY --chmod=0755 images/workspace/remote-control.sh /usr/local/bin/hatch-remote-control
COPY --chmod=0755 images/workspace/forge.sh /usr/local/bin/hatch-forge
COPY --chmod=0755 images/workspace/setup.sh /usr/local/bin/hatch-setup
USER 1000:1000
WORKDIR /home/hatch
EXPOSE 2222 8222 8224
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/hatch-activity", "--"]
CMD ["/usr/local/bin/hatch-workspace-start"]
