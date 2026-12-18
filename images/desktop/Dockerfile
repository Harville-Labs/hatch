FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY crew/go.mod crew/go.sum ./crew/
RUN go mod download
COPY cmd/hatch-desktop ./cmd/hatch-desktop
COPY internal/screen ./internal/screen
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/hatch-desktop ./cmd/hatch-desktop

# noVNC is static files that websockify serves. Debian's package depends on Node.js for its build tools,
# so the files are copied from a stage of their own and Node.js stays out of the image.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS novnc
RUN apt-get update && apt-get install -y --no-install-recommends novnc

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
      org.opencontainers.image.licenses=Apache-2.0
RUN apt-get update \
 && apt-get install -y --no-install-recommends tini bash tigervnc-standalone-server openbox websockify \
      xfonts-base fonts-dejavu-core \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 1000 --user-group --create-home --home-dir /home/desktop --shell /bin/bash desktop
COPY --from=novnc /usr/share/novnc /usr/share/novnc
COPY --from=build /out/hatch-desktop /usr/local/bin/hatch-desktop
COPY --chmod=0755 images/desktop/start.sh /usr/local/bin/hatch-desktop-start
USER 1000:1000
WORKDIR /home/desktop
EXPOSE 8223
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/hatch-desktop-start"]
