FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY charts/hatch ./charts/hatch
COPY examples ./examples
COPY internal ./internal
RUN go vet ./... && go test ./...
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/hatch-api ./cmd/hatch-api

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.source=https://github.com/Harville-Labs/hatch \
      org.opencontainers.image.licenses=Apache-2.0
COPY --from=build /out/hatch-api /hatch-api
USER 65532:65532
EXPOSE 2222 8080
ENTRYPOINT ["/hatch-api"]
