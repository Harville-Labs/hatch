#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

unpinned=$(
  awk '/^[[:space:]-]*uses:/ && !/uses: [^@[:space:]]+@[0-9a-f]{40} +# v[0-9]+\.[0-9]+\.[0-9]+$/ {
    print FILENAME ":" FNR ":1 Pin the action by its full commit SHA with the release as a comment, like `uses: actions/checkout@<40-hex sha>  # v4.4.0`."
  }' .github/workflows/*.yml
  awk '
  FNR == 1 { delete stages }
  toupper($1) == "FROM" {
    i = 2; while ($i ~ /^--/) i++
    ref = $i
    if (toupper($(i + 1)) == "AS") stages[$(i + 2)] = 1
  }
  toupper($1) == "COPY" { ref = ""; for (i = 2; i <= NF; i++) if ($i ~ /^--from=/) ref = substr($i, 8) }
  (toupper($1) == "FROM" || toupper($1) == "COPY") && ref != "" {
    stage = ref; sub(/\$\{[^}]*\}.*/, "", stage)
    known = (ref == "scratch" || ref in stages)
    for (s in stages) if (stage != ref && index(s, stage) == 1) known = 1
    if (!known && ref !~ /^[^@]+:[^@]+@sha256:[0-9a-f]{64}$/)
      print FILENAME ":" FNR ":1 Pin the base image by tag and digest, like `debian:trixie-slim@sha256:<64 hex>`, so Renovate can bump both."
    ref = ""
  }' images/*/Dockerfile
)
[ -z "$unpinned" ] || {
  printf '%s\n' "$unpinned"
  exit 1
}
