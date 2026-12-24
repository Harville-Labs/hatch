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
  kubernetes_api_answers() {
    timeout 2 bash -c "</dev/tcp/$KUBERNETES_SERVICE_HOST/$KUBERNETES_SERVICE_PORT" 2>/dev/null
  }
  tries=0
  while kubernetes_api_answers; do
    echo "hatch: waiting for the cluster to apply this workspace's egress NetworkPolicy"
    tries=$((tries + 1))
    if [ "$tries" -ge 60 ]; then
      echo "hatch: the cluster doesn't enforce this workspace's egress NetworkPolicy: the Kubernetes API still answers" >&2
      exit 1
    fi
    sleep 1
  done
  session=$(sed -n 's/^SetEnv //p' /etc/hatch/sshd/sshd_config)
  for name in $HATCH_EGRESS_ENV; do
    session="$session $name=$(printenv "$name")"
  done
  set -- -o "SetEnv=$session"
fi
for harness in ${HATCH_REMOTE_CONTROL:-}; do
  /usr/local/bin/hatch-remote-control "$harness" </dev/null &
done
if [ -n "${HATCH_REPO:-}${HATCH_SETUP:-}" ]; then
  rm -f "$HOME/.local/state/hatch/setup.state"
  /usr/local/bin/hatch-setup </dev/null &
fi
exec /usr/sbin/sshd -D -e -f /etc/hatch/sshd/sshd_config -h "$key" "$@"
