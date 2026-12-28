#!/bin/sh
set -eu

key=/home/hatch/.local/state/hatch/ssh_host_ed25519_key
if [ ! -f "$key" ]; then
  mkdir -p "$(dirname "$key")"
  ssh-keygen -q -t ed25519 -N '' -C hatch-workspace -f "$key"
fi
chmod 600 "$key"
if [ -n "${HATCH_EGRESS_ENV:-}" ]; then
  cat /etc/ssl/certs/ca-certificates.crt /etc/hatch/egress/ca.crt >"$SSL_CERT_FILE.tmp"
  mv -f "$SSL_CERT_FILE.tmp" "$SSL_CERT_FILE"
  session=$(sed -n 's/^SetEnv //p' /etc/hatch/sshd/sshd_config)
  for name in $HATCH_EGRESS_ENV; do
    session="$session $name=$(printenv "$name")"
  done
  set -- -o "SetEnv=$session"
fi
mkdir -p "$HOME/.rustup/toolchains" && ln -sfn /usr/local/rust "$HOME/.rustup/toolchains/hatch" ||
  echo "hatch-workspace-start: could not link the image's Rust toolchain into ~/.rustup" >&2
/usr/local/bin/hatch-connect-mcp </dev/null
for harness in ${HATCH_REMOTE_CONTROL:-}; do
  /usr/local/bin/hatch-remote-control "$harness" </dev/null &
done
for move in "$HOME"/.local/state/hatch/moves/*/; do
  [ -f "$move/harness" ] || continue
  /usr/local/bin/hatch-remote-control "$(cat "$move/harness")" "$(basename "$move")" </dev/null &
done
if [ -n "${HATCH_REPO:-}${HATCH_SETUP:-}" ]; then
  rm -f "$HOME/.local/state/hatch/setup.state"
  /usr/local/bin/hatch-setup </dev/null &
fi
exec /usr/sbin/sshd -D -e -f /etc/hatch/sshd/sshd_config -h "$key" "$@"
