#!/bin/sh
# Overlayfs can't use virtiofs, which is how a Kata VM sees a filesystem volume, as its upper layer.
# So Docker's data lives on a raw block volume: the VM sees it as a disk of its own.
set -eu
disk=/dev/hatch-docker
root=/var/lib/docker

if [ ! -b "$disk" ]; then
  echo "error: $disk is not a block device. The docker volume claim needs volumeMode: Block and the docker container a volumeDevices entry at $disk; see charts/hatch/files/workspace.yaml." >&2
  exit 1
fi
# blkid -p also exits 2 when it can't read the device, so prove it reads before taking 2 to mean blank.
if ! dd if="$disk" of=/dev/null bs=1M count=1 2>/dev/null; then
  echo "error: can't read $disk, so it was left unformatted. Check the volume's health in your storage system." >&2
  exit 1
fi
status=0
type=$(blkid -p -o value -s TYPE "$disk") || status=$?
case $status in
  0)
    if [ "$type" != ext4 ]; then
      echo "error: $disk holds ${type:-a partition table or another signature}, not ext4, so it was left as it is. hatch formats only a blank disk; delete the workspace's docker-<name> claim to start it empty." >&2
      exit 1
    fi
    ;;
  2) mkfs.ext4 -q -L hatch-docker "$disk" ;;
  *)
    echo "error: blkid exited $status probing $disk, so it was left unformatted." >&2
    exit 1
    ;;
esac
# docker:dind declares VOLUME /var/lib/docker, so the runtime has already mounted an anonymous volume there.
mount -t ext4 "$disk" "$root"
exec dockerd-entrypoint.sh "$@"
