FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/hatch-activity ./cmd/hatch-activity
COPY internal/activity ./internal/activity
COPY internal/idle ./internal/idle
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/hatch-activity ./cmd/hatch-activity

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
      org.opencontainers.image.licenses=Apache-2.0
RUN apt-get update \
 && apt-get install -y --no-install-recommends openssh-server git curl ca-certificates bash tar procps tini \
 && rm -rf /var/lib/apt/lists/* /etc/ssh/ssh_host_* \
 && useradd --uid 1000 --user-group --create-home --home-dir /home/hatch --shell /bin/bash hatch \
 && usermod --password '*' hatch \
 && mkdir -p /run/sshd
COPY --from=docker:29.10.2-cli@sha256:04cbc2724f4e80bad1647a05ba727c85e1dc6f48a75022438d5865a593109798 /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker:29.10.2-cli@sha256:04cbc2724f4e80bad1647a05ba727c85e1dc6f48a75022438d5865a593109798 /usr/local/libexec/docker/cli-plugins /usr/local/libexec/docker/cli-plugins
COPY --from=build /out/hatch-activity /usr/local/bin/hatch-activity
COPY --chmod=0755 images/workspace/start.sh /usr/local/bin/hatch-workspace-start
USER 1000:1000
WORKDIR /home/hatch
EXPOSE 2222 8222
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/hatch-activity", "--"]
CMD ["/usr/local/bin/hatch-workspace-start"]
