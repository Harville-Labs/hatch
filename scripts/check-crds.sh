#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

generated=$(mktemp -d)
trap 'rm -rf "$generated"' EXIT
scripts/generate.sh "$generated"
diff -r charts/hatch/crds "$generated"
