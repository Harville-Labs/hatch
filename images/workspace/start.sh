#!/bin/sh
# Starts sshd with this workspace's own host key, made on first start and kept on the home volume.
set -eu

key=/home/hatch/.local/state/hatch/ssh_host_ed25519_key
if [ ! -f "$key" ]; then
  mkdir -p "$(dirname "$key")"
  ssh-keygen -q -t ed25519 -N '' -C hatch-workspace -f "$key"
fi
# fsGroup can make the key group-readable when the volume mounts, and sshd refuses such a host key.
chmod 600 "$key"
exec /usr/sbin/sshd -D -e -f /etc/hatch/sshd/sshd_config -h "$key"
