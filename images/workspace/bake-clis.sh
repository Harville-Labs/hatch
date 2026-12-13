#!/bin/sh
# Downloads the agent CLIs Remote Control runs into /opt/hatch/cli at the versions the Dockerfile pins, checking each
# download against the checksum its vendor publishes. /opt/hatch/cli/bin/<cli> links to hatch-cli, which runs it.
set -eu

root=/opt/hatch/cli
mkdir -p "$root/bin"
case $TARGETARCH in
  amd64) claude=linux-x64 codex=x86_64-unknown-linux-musl t3=linux-x64 opencode=linux-x64 ;;
  arm64) claude=linux-arm64 codex=aarch64-unknown-linux-musl t3=linux-arm64 opencode=linux-arm64 ;;
  *) echo "bake-clis: no agent CLIs for $TARGETARCH" >&2; exit 1 ;;
esac

fetch() {
  curl -fsSL --retry 3 -o "$2" "$1"
}

sha256() {
  echo "$2  $1" | sha256sum -c --quiet - || { echo "bake-clis: checksum mismatch for $1" >&2; exit 1; }
}

baked() {
  echo "$2" >"$root/$1/VERSION"
  ln -s /usr/local/bin/hatch-cli "$root/bin/$1"
  "$3" --version >/dev/null
}

tmp=$(mktemp -d)

base=https://downloads.claude.ai/claude-code-releases/$CLAUDE_VERSION
fetch "$base/manifest.json" "$tmp/claude.json"
fetch "$base/$claude/claude" "$tmp/claude"
sha256 "$tmp/claude" "$(jq -r --arg p "$claude" '.platforms[$p].checksum' "$tmp/claude.json")"
mkdir -p "$root/claude"
install -m 0755 "$tmp/claude" "$root/claude/claude"
baked claude "$CLAUDE_VERSION" "$root/claude/claude"

base=https://github.com/openai/codex/releases/download/rust-v$CODEX_VERSION
fetch "$base/codex-package_SHA256SUMS" "$tmp/codex.sums"
fetch "$base/codex-package-$codex.tar.gz" "$tmp/codex.tar.gz"
sha256 "$tmp/codex.tar.gz" "$(awk -v a="codex-package-$codex.tar.gz" '$2 == a {print $1}' "$tmp/codex.sums")"
mkdir -p "$root/codex"
tar -xzf "$tmp/codex.tar.gz" -C "$root/codex"
baked codex "$CODEX_VERSION" "$root/codex/bin/codex"

base=https://github.com/pingdotgg/t3code/releases/download/v$T3_VERSION
fetch "$base/SHA256SUMS" "$tmp/t3.sums"
fetch "$base/t3-$T3_VERSION-$t3.tar.gz" "$tmp/t3.tar.gz"
sha256 "$tmp/t3.tar.gz" "$(awk -v a="t3-$T3_VERSION-$t3.tar.gz" '$2 == a || $2 == "*" a {print $1}' "$tmp/t3.sums")"
mkdir -p "$root/t3"
tar -xzf "$tmp/t3.tar.gz" -C "$root/t3" --strip-components=1
baked t3 "$T3_VERSION" "$root/t3/t3"

meta=$(curl -fsSL --retry 3 "https://registry.npmjs.org/@opencode%2fcli-$opencode/$OPENCODE_VERSION")
fetch "$(echo "$meta" | jq -r .dist.tarball)" "$tmp/opencode.tgz"
want=$(echo "$meta" | jq -r .dist.integrity)
got="sha512-$(openssl dgst -sha512 -binary "$tmp/opencode.tgz" | base64 -w0)"
[ "$got" = "$want" ] || { echo "bake-clis: integrity mismatch for opencode" >&2; exit 1; }
mkdir -p "$root/opencode"
tar -xzf "$tmp/opencode.tgz" -C "$tmp"
install -m 0755 "$tmp/package/bin/opencode" "$root/opencode/opencode"
baked opencode "$OPENCODE_VERSION" "$root/opencode/opencode"

rm -rf "$tmp"
