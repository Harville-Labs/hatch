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
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/hatch ./cmd/hatch-plugin \
    && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/hatch-idler ./cmd/hatch-idler

FROM farmer1992/sshpiperd:v1.6.3@sha256:e46ce89b6c1370ebd9a03ce753418202660b665bc089d8199b9713339178cdeb
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
    org.opencontainers.image.licenses=Apache-2.0
RUN rm /sshpiperd/plugins/*
COPY --from=build /out/hatch /sshpiperd/plugins/hatch
COPY --from=build /out/hatch-idler /usr/local/bin/hatch-idler
ENV PLUGIN=hatch \
    SSHPIPERD_LOGIN_GRACE_TIME=120s \
    SSHPIPERD_DROP_HOSTKEYS_MESSAGE=true \
    SSHPIPERD_ADMIN_GRPC_ADDRESS=127.0.0.1 \
    SSHPIPERD_ADMIN_GRPC_PORT=2224 \
    SSHPIPERD_ADMIN_GRPC_INSECURE=true
