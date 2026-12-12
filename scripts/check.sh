#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

scripts/check-file-length.sh

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  echo "error: gofmt would change these files; run \`gofmt -w .\`:" >&2
  echo "$unformatted" >&2
  exit 1
fi

generated=$(mktemp -d)
trap 'rm -rf "$generated"' EXIT
scripts/generate.sh "$generated"
if ! diff -r charts/hatch/crds "$generated" >&2; then
  echo "error: charts/hatch/crds is out of date with api/; run \`scripts/generate.sh\`" >&2
  exit 1
fi

go vet ./...
go test ./...
helm lint --strict charts/hatch
