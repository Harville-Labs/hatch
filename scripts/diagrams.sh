#!/bin/sh
set -eu
cd "$(dirname "$0")/diagrams"
npm ci --no-audit --no-fund --silent
npx playwright install --only-shell chromium >/dev/null
node render.ts "$@"
