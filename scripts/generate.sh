#!/bin/sh
# Regenerates the CRDs in charts/hatch/crds from the Go types in api/.
# Usage: scripts/generate.sh [output-dir]
set -eu
cd "$(dirname "$0")/.."

go tool controller-gen crd paths=./api/... output:crd:dir="${1:-charts/hatch/crds}"
