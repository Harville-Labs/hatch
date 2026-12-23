#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

status=0
for source in docs/assets/diagrams/*.excalidraw; do
  grep -qF "hatch-diagram-source: $(git hash-object "$source")" "${source%.excalidraw}.svg" 2>/dev/null && continue
  echo "$source:1:1 This drawing changed since its .svg was rendered. Run \`scripts/diagrams.sh\`."
  status=1
done
exit "$status"
