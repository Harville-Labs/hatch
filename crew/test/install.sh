#!/bin/sh
# Runs crew's real install script in clean Linux containers (amd64 with curl, arm64 with busybox wget) against a
# stand-in release served on a Docker network: it must install, run doctor, upgrade in place on a second run, and
# refuse a download whose checksum doesn't match.
set -eu
cd "$(dirname "$0")/../.."

work=$(mktemp -d)
net=crew-install-$$
server=crew-release-$$
# shellcheck disable=SC2329 # trap runs it
cleanup() {
  docker rm -f "$server" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

scripts/release.sh crew v0.0.1 "$work/v0.0.1" >/dev/null
scripts/release.sh crew v0.0.2 "$work/v0.0.2" >/dev/null
mkdir -p "$work/bad"
cp "$work/v0.0.1/crew-checksums.txt" "$work/bad/"
for f in "$work"/v0.0.1/crew-linux-*; do printf 'tampered' >"$work/bad/$(basename "$f")"; done
sed -e "s|^version='@VERSION@'|version='v0.0.1'|" -e "s|^hatch='@HATCH_URL@'|hatch='https://hatch.example.com'|" \
  crew/install/install.sh >"$work/install.sh"
grep -q "^version='v0.0.1'" "$work/install.sh"

docker network create "$net" >/dev/null
docker run -d --name "$server" --network "$net" -v "$work:/srv:ro" -w /srv python:3-alpine python -m http.server 8000 >/dev/null
sleep 2

check() {
  platform=$1 image=$2 setup=$3
  echo "== $platform ($image)"
  docker run --rm --platform "$platform" --network "$net" -v "$work:/w:ro" "$image" sh -euc "
    $setup
    adduser -D bot 2>/dev/null || useradd -m bot
    su bot -c '
      set -eu
      CREW_DOWNLOAD_BASE=http://$server:8000/v0.0.1 sh /w/install.sh >/tmp/first 2>&1 || { cat /tmp/first; exit 1; }
      grep -q \"Installed crew v0.0.1\" /tmp/first
      grep -q \"Backend: hatch at https://hatch.example.com\" /tmp/first
      grep -q \"https://hatch.example.com/account\" /tmp/first
      CREW_VERSION=v0.0.2 CREW_DOWNLOAD_BASE=http://$server:8000/v0.0.2 sh /w/install.sh >/tmp/second 2>&1 || { cat /tmp/second; exit 1; }
      [ \"\$(~/.local/bin/crew version)\" = \"crew v0.0.2\" ]
      if CREW_DOWNLOAD_BASE=http://$server:8000/bad sh /w/install.sh >/tmp/bad 2>&1; then echo tampered download installed; exit 1; fi
      grep -q \"checksum is\" /tmp/bad
      [ \"\$(~/.local/bin/crew version)\" = \"crew v0.0.2\" ]
      stat -c %a ~/.config/crew/config.json
      sed -n \"/Agents on this machine/,/Next steps/p\" /tmp/first
    '
  "
  echo "ok: installed, ran doctor, upgraded in place, refused a tampered download"
}
check linux/amd64 debian:trixie-slim "apt-get update -qq >/dev/null && apt-get install -y -qq curl ca-certificates >/dev/null 2>&1"
check linux/arm64 alpine:3 ":"
