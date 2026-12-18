#!/bin/sh
# Runs crew on its own in a container holding only the crew binary and stand-in agent CLIs that print the real JSON
# shapes: every harness's task, follow-up and cancel, over stdio MCP and over streamable HTTP with a bearer token.
set -eu
cd "$(dirname "$0")/../.."

arch=$(docker version --format '{{.Server.Arch}}')
work=$(mktemp -d)
image=crew-standalone:test
container=crew-standalone-$$
# shellcheck disable=SC2329 # trap runs it
cleanup() {
  docker rm -f "$container" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

(cd crew && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-X main.version=test" -o "$work/crew" ./cmd/crew)
(cd crew && go build -o "$work/driver" ./test/driver)
cp -R crew/test/bin "$work/bin"
cat >"$work/Dockerfile" <<'DOCKERFILE'
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
RUN useradd -m bot
COPY crew bin/ /usr/local/bin/
USER bot
WORKDIR /home/bot
DOCKERFILE
docker build -q -t "$image" "$work" >/dev/null

echo "== stdio"
docker run -d --name "$container" -p 127.0.0.1::8765 "$image" crew serve --listen 0.0.0.0:8765 >/dev/null
"$work/driver" stdio exec -i "$container" crew mcp --state-dir /home/bot/stdio-tasks
grep -q -- '--resume 11111111-2222-3333-4444-555555555555' <<RUNS
$(docker exec "$container" cat /home/bot/runs)
RUNS

echo "== http"
port=$(docker port "$container" 8765/tcp | head -n 1 | sed 's/.*://')
token=$(docker exec "$container" cat /home/bot/.config/crew/serve-token)
"$work/driver" http "http://127.0.0.1:$port/mcp" "$token" check-wrong-token
