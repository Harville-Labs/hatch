FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS web
WORKDIR /web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci
COPY web/vite.config.ts web/tsconfig.json ./
COPY web/src ./src
COPY web/static ./static
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
RUN apk add --no-cache bash git
COPY go.mod go.sum ./
COPY crew/go.mod crew/go.sum ./crew/
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY charts/hatch ./charts/hatch
COPY examples ./examples
COPY internal ./internal
COPY crew ./crew
COPY images/workspace/remote-control.sh ./images/workspace/remote-control.sh
COPY images/gateway/Dockerfile ./images/gateway/Dockerfile
COPY docs/use/openapi.json ./docs/use/openapi.json
RUN --mount=type=cache,target=/root/.cache/go-build go vet ./... && go test ./...
ARG VERSION=dev TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/hatch-api ./cmd/hatch-api

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
    org.opencontainers.image.licenses=Apache-2.0
COPY --from=build /out/hatch-api /hatch-api
COPY --from=web /web/build /web
USER 65532:65532
EXPOSE 2222 8080
ENTRYPOINT ["/hatch-api"]
