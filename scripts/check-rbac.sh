#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

golden=test/rbac.golden.yaml
rendered=$(helm template hatch charts/hatch --namespace hatch --set isolation.allowRunc=true --set egress.enabled=true \
  -s templates/role.yaml -s templates/api-role.yaml -s templates/idler.yaml -s templates/egress-role.yaml |
  awk '/^  labels:/ { skip = 1; next } skip && /^    / { next } { skip = 0; print }')

if [ "${1:-}" = --update ]; then
  printf '%s\n' "$rendered" >"$golden"
  exit 0
fi
if ! printf '%s\n' "$rendered" | diff -u "$golden" -; then
  echo "The chart's Kubernetes grants changed. Each grant is a security boundary, so make sure the change is intended, then run \`scripts/check-rbac.sh --update\` and commit $golden"
  exit 1
fi
