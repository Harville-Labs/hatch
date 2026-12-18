#!/bin/sh
# Starts each harness's Remote Control supervisor named in HATCH_REMOTE_CONTROL, and hatch-setup when the workspace has
# a repo or setup command, then sshd with this workspace's own host key, made on first start and kept on the home volume.
set -eu

key=/home/hatch/.local/state/hatch/ssh_host_ed25519_key
if [ ! -f "$key" ]; then
  mkdir -p "$(dirname "$key")"
  ssh-keygen -q -t ed25519 -N '' -C hatch-workspace -f "$key"
fi
# fsGroup can make the key group-readable when the volume mounts, and sshd refuses such a host key.
chmod 600 "$key"
for harness in ${HATCH_REMOTE_CONTROL:-}; do
  /usr/local/bin/hatch-remote-control "$harness" </dev/null &
done
if [ -n "${HATCH_REPO:-}${HATCH_SETUP:-}" ]; then
  rm -f "$HOME/.local/state/hatch/setup.state"
  /usr/local/bin/hatch-setup </dev/null &
fi
exec /usr/sbin/sshd -D -e -f /etc/hatch/sshd/sshd_config -h "$key"
