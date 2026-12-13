FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/hatch-activity ./cmd/hatch-activity
COPY internal/activity ./internal/activity
COPY internal/idle ./internal/idle
COPY cmd/hatch-computer ./cmd/hatch-computer
COPY internal/computer ./internal/computer
COPY internal/screen ./internal/screen
COPY cmd/hatch-login ./cmd/hatch-login
COPY internal/login ./internal/login
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/hatch-activity ./cmd/hatch-computer ./cmd/hatch-login

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS clis
RUN apt-get update \
 && apt-get install -y --no-install-recommends curl ca-certificates jq openssl \
 && rm -rf /var/lib/apt/lists/*
# renovate: datasource=npm depName=@anthropic-ai/claude-code
ARG CLAUDE_VERSION=2.1.332
# renovate: datasource=github-releases depName=openai/codex extractVersion=^rust-v(?<version>.+)$
ARG CODEX_VERSION=0.177.4
# renovate: datasource=github-releases depName=pingdotgg/t3code extractVersion=^v(?<version>.+)$
ARG T3_VERSION=0.1.16
# renovate: datasource=npm depName=@opencode/cli
ARG OPENCODE_VERSION=2.5.1
ARG TARGETARCH
RUN --mount=type=bind,source=images/workspace/bake-clis.sh,target=/bake-clis.sh sh /bake-clis.sh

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
COPY --from=clis /opt/hatch/cli /opt/hatch/cli
COPY --chmod=0644 images/workspace/profile.sh /etc/profile.d/hatch.sh
COPY --from=build /out/hatch-activity /out/hatch-computer /out/hatch-login /usr/local/bin/
COPY --chmod=0755 images/workspace/start.sh /usr/local/bin/hatch-workspace-start
COPY --chmod=0755 images/workspace/remote-control.sh /usr/local/bin/hatch-remote-control
COPY --chmod=0755 images/workspace/cli.sh /usr/local/bin/hatch-cli
USER 1000:1000
WORKDIR /home/hatch
EXPOSE 2222 8222 8224
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/hatch-activity", "--"]
CMD ["/usr/local/bin/hatch-workspace-start"]
