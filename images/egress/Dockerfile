FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY crew/go.mod crew/go.sum ./crew/
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY crew ./crew
RUN --mount=type=cache,target=/root/.cache/go-build go vet ./cmd/hatch-egress ./internal/egress/... && go test ./internal/egress/...
ARG VERSION=dev TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/hatch-egress ./cmd/hatch-egress

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
    org.opencontainers.image.licenses=Apache-2.0
COPY --from=build /out/hatch-egress /hatch-egress
USER 65532:65532
EXPOSE 3128
ENTRYPOINT ["/hatch-egress"]
