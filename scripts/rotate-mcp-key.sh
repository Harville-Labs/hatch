#!/bin/sh
# Replaces a workspace's key to the hatch MCP server. The gateway refuses the old key as soon as this
# returns; the workspace sees the new one once kubelet refreshes the mounted Secret, usually within
# a minute or two.
#
# Usage: scripts/rotate-mcp-key.sh <namespace> <workspace>
set -eu

if [ $# -ne 2 ]; then
  echo "usage: $0 <namespace> <workspace>" >&2
  exit 2
fi
namespace=$1
workspace=$2

if ! kubectl -n "$namespace" get secret "hatch-mcp-$workspace" >/dev/null 2>&1; then
  echo "error: workspace $workspace has no Secret hatch-mcp-$workspace. Only workspaces create_workspace made have an MCP key; recreate the workspace with it to get one." >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
ssh-keygen -q -t ed25519 -N '' -C hatch-mcp -f "$work/key"

kubectl -n "$namespace" patch secret "hatch-mcp-$workspace" --type=merge \
  -p "{\"data\":{\"id_ed25519\":\"$(base64 <"$work/key" | tr -d '\n')\"}}" >/dev/null
kubectl -n "$namespace" annotate --overwrite sandbox "$workspace" \
  "hatch.harville.dev/mcp-key=$(cut -d' ' -f1,2 "$work/key.pub")" >/dev/null
echo "rotated the MCP key of workspace $workspace"
