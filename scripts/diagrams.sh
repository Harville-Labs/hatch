#!/bin/sh
# Renders each docs/assets/diagrams/*.excalidraw to the .svg beside it. Needs Node 22.18 or later.
# Pass --png <dir> to also write PNG previews at 2x.
set -eu
cd "$(dirname "$0")/diagrams"
npm ci --no-audit --no-fund --silent
npx playwright install --only-shell chromium >/dev/null
node render.ts "$@"
