# renovate: datasource=github-releases depName=cli/cli extractVersion=^v(?<version>.+)$
ARG GH_VERSION=2.107.0
# renovate: datasource=gitlab-releases depName=gitlab-org/cli extractVersion=^v(?<version>.+)$
ARG GLAB_VERSION=1.139.0
# renovate: datasource=github-releases depName=pingdotgg/t3code extractVersion=^v(?<version>.+)$
ARG T3_VERSION=0.1.17
# renovate: datasource=github-releases depName=google-antigravity/antigravity-cli extractVersion=^(?<version>.+)$
ARG AGY_VERSION=1.6.4
ARG WITH_CLAUDE=false WITH_T3=false WITH_ANTIGRAVITY=false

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

FROM scratch AS t3-amd64
ARG T3_VERSION
ADD --checksum=sha256:bf4f5fb427ccc44d980f67884252febc8f34f5902ac07734c1cac2b2b33f332e https://github.com/pingdotgg/t3code/releases/download/v${T3_VERSION}/t3-${T3_VERSION}-linux-x64.tar.gz /t3.tar.gz

FROM scratch AS t3-arm64
ARG T3_VERSION
ADD --checksum=sha256:16e3f22dcad0a3263d8c8908961ab085a7ccdfcbc69abd9400f262a7def0f931 https://github.com/pingdotgg/t3code/releases/download/v${T3_VERSION}/t3-${T3_VERSION}-linux-arm64.tar.gz /t3.tar.gz

FROM scratch AS agy-amd64
ARG AGY_VERSION
ADD --checksum=sha256:67034c90fbd89a50bf474a1031c2aef8a4af9233ee9bab085a103636cd417ff0 https://github.com/google-antigravity/antigravity-cli/releases/download/${AGY_VERSION}/agy_cli_linux_x64.tar.gz /agy.tar.gz

FROM scratch AS agy-arm64
ARG AGY_VERSION
ADD --checksum=sha256:eeade1b2b4f13bb950c1eceea202ba3ed3476ddc09a356ee442c711293361564 https://github.com/google-antigravity/antigravity-cli/releases/download/${AGY_VERSION}/agy_cli_linux_arm64.tar.gz /agy.tar.gz

FROM t3-${TARGETARCH} AS t3
FROM agy-${TARGETARCH} AS agy

FROM node:26.15.0-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818 AS clis
WORKDIR /out/usr/local/lib/hatch-clis
COPY images/workspace/clis/default/ ./
RUN npm ci --ignore-scripts --no-audit --no-fund \
    && rm -r node_modules/@openai/codex-linux-*/vendor/*/codex-resources/voice \
    && mv -f node_modules/@pnpm/exe.linux-*/pnpm node_modules/@pnpm/exe.linux-*/LICENSE node_modules/pnpm/ \
    && rm -r node_modules/@pnpm \
    && mv node_modules/@opencode/cli-linux-*/bin/opencode opencode \
    && rm -r node_modules/@opencode \
    && mkdir ../../bin \
    && ln -s ../lib/hatch-clis/node_modules/@openai/codex/bin/codex.js ../../bin/codex \
    && ln -s ../lib/hatch-clis/opencode ../../bin/opencode \
    && for name in pnpm pn pnpx pnx; do ln -s ../lib/hatch-clis/node_modules/pnpm/pnpm "../../bin/$name"; done
COPY images/workspace/clis/licenses/ ./licenses/

FROM scratch AS claude-false
FROM node:26.15.0-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818 AS claude-build
WORKDIR /out/usr/local/lib/hatch-claude
COPY images/workspace/clis/claude/ ./
RUN npm ci --ignore-scripts --no-audit --no-fund \
    && mkdir ../../bin \
    && for binary in node_modules/@anthropic-ai/claude-code-linux-*/claude; do ln -s "../lib/hatch-claude/$binary" ../../bin/claude; done
FROM scratch AS claude-true
COPY --from=claude-build /out/ /

FROM scratch AS t3-false
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS t3-build
WORKDIR /out/usr/local
RUN --mount=from=t3,target=/mnt/t3 mkdir -p bin lib/hatch-t3 \
    && tar -xzf /mnt/t3/t3.tar.gz -C lib/hatch-t3 --strip-components=1 --no-same-owner \
    && ln -s ../lib/hatch-t3/t3 bin/t3
FROM scratch AS t3-true
COPY --from=t3-build /out/ /

FROM scratch AS agy-false
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS agy-build
WORKDIR /out/usr/local/bin
RUN --mount=from=agy,target=/mnt/agy tar -xzf /mnt/agy/agy.tar.gz --no-same-owner --transform=s/^antigravity$/agy/
FROM scratch AS agy-true
COPY --from=agy-build /out/ /

FROM claude-${WITH_CLAUDE} AS with-claude
FROM t3-${WITH_T3} AS with-t3
FROM agy-${WITH_ANTIGRAVITY} AS with-agy

FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS go
RUN rm -r /usr/local/go/api /usr/local/go/doc /usr/local/go/test

FROM rust:1.100.1-slim-trixie@sha256:ad7ede69a91f2774ba938f9beeb7971568f056854f269b7be7b27cfb4d72062e AS rust
RUN rustup component add clippy rustfmt \
    && mkdir -p /out/etc/rustup /out/usr/local \
    && printf 'version = "12"\ndefault_toolchain = "hatch"\nprofile = "minimal"\n' >/out/etc/rustup/settings.toml \
    && mv /usr/local/rustup/toolchains/* /out/usr/local/rust \
    && rm -r /out/usr/local/rust/share/man \
    && mv /usr/local/cargo/bin /out/usr/local/bin \
    && chmod -R go-w /out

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
COPY internal/spawn ./internal/spawn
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
        pkg-config libssl-dev openjdk-21-jdk-headless maven ruby ruby-dev bundler \
        php-cli php-curl php-mbstring php-xml php-zip composer \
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
COPY --link --from=go /usr/local/go /usr/local/go
COPY --link --from=rust /out/ /
COPY --link --from=oven/bun:1.5.0-debian@sha256:5093ee12bc622d7a9bff71ead39a6f248e68d4161646ed6a208daa9464464709 /usr/local/bin/bun /usr/local/bin/bun
RUN ln -s ../go/bin/go ../go/bin/gofmt /usr/local/bin/ \
    && ln -s bun /usr/local/bin/bunx \
    && printf 'install: --user-install --bindir ~/.local/bin\nupdate: --user-install --bindir ~/.local/bin\n' >/etc/gemrc
RUN --mount=from=gh,target=/mnt/gh --mount=from=glab,target=/mnt/glab \
        tar -xzf /mnt/gh/gh.tar.gz -C /usr/local/bin --strip-components=2 --wildcards '*/bin/gh' \
    && tar -xzf /mnt/glab/glab.tar.gz -C /usr/local/bin --strip-components=1 bin/glab
COPY --link --from=clis /out/ /
COPY --link --from=with-claude / /
COPY --link --from=with-t3 / /
COPY --link --from=with-agy / /
COPY --chmod=0644 images/workspace/gitconfig /etc/gitconfig
COPY --chmod=0644 images/workspace/profile.sh /etc/profile.d/hatch.sh
COPY --from=build /out/hatch-activity /out/hatch-computer /out/hatch-login /out/crew /usr/local/bin/
COPY --chmod=0755 images/workspace/start.sh /usr/local/bin/hatch-workspace-start
COPY --chmod=0755 images/workspace/remote-control.sh /usr/local/bin/hatch-remote-control
COPY --chmod=0755 images/workspace/move.sh /usr/local/bin/hatch-move
COPY --chmod=0755 images/workspace/threads/ /usr/local/lib/hatch/threads/
COPY --chmod=0755 images/workspace/forge.sh /usr/local/bin/hatch-forge
COPY --chmod=0755 images/workspace/setup.sh /usr/local/bin/hatch-setup
COPY --chmod=0755 images/workspace/connect-mcp.sh /usr/local/bin/hatch-connect-mcp
USER 1000:1000
WORKDIR /home/hatch
EXPOSE 2222 8222 8224
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/hatch-activity", "--"]
CMD ["/usr/local/bin/hatch-workspace-start"]
