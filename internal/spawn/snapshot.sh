#!/bin/bash
dir=$1 out=$(from_home "$2") name=$3
enter "$dir"
mkdir -p "$out"
rm -f "$out/work.bundle"
pack_work "$name"
have=(--not --remotes=origin)
if [ -z "$origin" ]; then
  have=()
  need_whole_history
fi
if [ -n "$(git rev-list -n 1 "$start" "${have[@]}")" ]; then
  git bundle create -q "$out/work.bundle" "refs/hatch/$name" "${have[@]}"
fi
printf '%s\n' "$start" "$top" "$origin" >"$out/info"
