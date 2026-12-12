#!/bin/sh
# Creates the three SSH key pairs hatch needs as Secrets in a namespace, before `helm install`.
# Helm can't write OpenSSH public keys, so the chart reads these Secrets instead of making them.
#
# Usage: scripts/create-keys.sh <namespace>
set -eu

if [ $# -ne 1 ]; then
  echo "usage: $0 <namespace>" >&2
  exit 2
fi
namespace=$1

for secret in hatch-gateway-keys hatch-workspace-keys hatch-api-keys; do
  if kubectl -n "$namespace" get secret "$secret" >/dev/null 2>&1; then
    echo "error: Secret $secret already exists in $namespace. Delete it first to rotate keys; workspaces and clients that pinned the old keys must be updated." >&2
    exit 1
  fi
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

ssh-keygen -q -t ed25519 -N '' -C hatch-gateway -f "$work/gateway_host"
ssh-keygen -q -t ed25519 -N '' -C hatch-upstream -f "$work/upstream"
ssh-keygen -q -t ed25519 -N '' -C hatch-api -f "$work/api_host"

kubectl -n "$namespace" create secret generic hatch-gateway-keys \
  --from-file=ssh_host_ed25519_key="$work/gateway_host" \
  --from-file=ssh_host_ed25519_key.pub="$work/gateway_host.pub" \
  --from-file=upstream_key="$work/upstream" \
  --from-file=api_host_key.pub="$work/api_host.pub"

kubectl -n "$namespace" create secret generic hatch-workspace-keys \
  --from-file=authorized_keys="$work/upstream.pub"

kubectl -n "$namespace" create secret generic hatch-api-keys \
  --from-file=ssh_host_ed25519_key="$work/api_host" \
  --from-file=authorized_keys="$work/upstream.pub"
