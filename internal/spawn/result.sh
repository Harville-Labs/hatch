#!/bin/bash
dir=$1 out=$(from_home "$2")
enter "$dir"
if ! base=$(git rev-parse -q --verify refs/hatch/base); then
  echo "its agent didn't start from a git repository; use run_command and read_file to get what it made"
  exit 1
fi
whole_submodules
mkdir -p "$out"
tree=$(worktree)
result=$(commit "$tree" -p "$base" -m "Work of a spawned agent")
git update-ref refs/hatch/result "$result"
changes --stat "$base" "$result" >"$out/stat"
changes -p -U3 --binary --full-index "$base" "$result" >"$out/patch"
have=()
if start=$(git rev-parse -q --verify refs/hatch/start); then
  have=(--not "$start")
fi
git bundle create -q "$out/result.bundle" refs/hatch/base refs/hatch/result "${have[@]}"
