#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

go tool controller-gen crd paths=./api/... output:crd:dir="${1:-charts/hatch/crds}"
