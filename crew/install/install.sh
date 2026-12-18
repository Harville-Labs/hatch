#!/bin/sh
# Installs crew, which lets an MCP client hand coding work to Claude Code, Codex and OpenCode on your own subscriptions.
# A hatch server fills in its version and URL before serving this script; run as is, it installs the latest release
# and leaves the hatch backend unset. It installs into ~/.local/bin without sudo and replaces an older crew there.
set -eu

version='@VERSION@'
hatch='@HATCH_URL@'
repo=https://github.com/Harville-Labs/hatch

fail() {
  echo "crew install: $*" >&2
  exit 1
}

case $version in
  @*) version=${CREW_VERSION:-latest} ;;
esac
case $hatch in
  @*) hatch="" ;;
esac
version=${CREW_VERSION:-$version}
case $version in
  latest | v[0-9]*) ;;
  *) fail "this hatch runs development build '$version', which has no crew release; rerun with CREW_VERSION set to a release tag such as v0.21.0" ;;
esac

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "crew runs on Linux and macOS; this is $(uname -s)" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "crew is built for amd64 and arm64; this machine is $(uname -m)" ;;
esac

if [ "$version" = latest ]; then
  base=$repo/releases/latest/download
else
  base=$repo/releases/download/$version
fi
# A test release can be served from elsewhere; the checksum check still applies.
base=${CREW_DOWNLOAD_BASE:-$base}
asset=crew-$os-$arch

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 2 --connect-timeout 20 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  fail "it needs curl or wget to download crew"
fi
if command -v sha256sum >/dev/null 2>&1; then
  sum() { sha256sum "$1" | cut -d ' ' -f 1; }
elif command -v shasum >/dev/null 2>&1; then
  sum() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
else
  fail "it needs sha256sum or shasum to check the download"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading $asset ($version)"
fetch "$base/$asset" "$tmp/crew" || fail "couldn't download $base/$asset"
fetch "$base/crew-checksums.txt" "$tmp/checksums" || fail "couldn't download $base/crew-checksums.txt"
want=$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1 }' "$tmp/checksums")
[ -n "$want" ] || fail "crew-checksums.txt lists no checksum for $asset; not installing it"
got=$(sum "$tmp/crew")
[ "$got" = "$want" ] || fail "$asset's checksum is $got, but the release lists $want; not installing it"

bin=$HOME/.local/bin
mkdir -p "$bin"
chmod 0755 "$tmp/crew"
mv -f "$tmp/crew" "$bin/.crew.new"
mv -f "$bin/.crew.new" "$bin/crew"
echo "Installed $("$bin/crew" version) at $bin/crew"
case :$PATH: in
  *:"$bin":*) ;;
  *) echo "Add $bin to your PATH, or run crew as $bin/crew." ;;
esac

if [ -n "$hatch" ]; then
  "$bin/crew" hatch url "$hatch"
fi
echo
"$bin/crew" doctor || true
echo
step=2
if [ -n "$hatch" ]; then
  step=3
  cat <<EOF
Next steps:
  1. Make an API token on hatch's Account page: $hatch/account
  2. Store it: $bin/crew hatch login
     It reads the token from stdin or asks for it, and keeps it in a file only you can read.
EOF
else
  cat <<EOF
Next steps:
  1. Sign in each agent you want to use: $bin/crew login claude (or codex, opencode)
EOF
fi
cat <<EOF
  $step. Add crew to your MCP client. Where it runs on this machine (stdio):
       {"mcpServers": {"crew": {"command": "$bin/crew", "args": ["mcp"]}}}
     For a client elsewhere (streamable HTTP with a bearer token), run
       $bin/crew serve --listen 127.0.0.1:8765
     and point the client at http://127.0.0.1:8765/mcp with the token that command names.
EOF
