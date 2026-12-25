#!/bin/bash
dir=$1 out=$(from_home "$2")
enter "$dir"
if ! base=$(git rev-parse -q --verify refs/hatch/base); then
  echo "its agent didn't start from a git repository; use run_command and read_file to get what it made"
  exit 1
fi
mkdir -p "$out"
git update-ref refs/hatch/result "$(commit "$(worktree)" -p "$base" -m "Work of a spawned agent")"
git diff --stat "$base" refs/hatch/result >"$out/stat"
git diff --binary "$base" refs/hatch/result >"$out/patch"
git bundle create -q "$out/result.bundle" refs/hatch/base refs/hatch/result --not "$base^"
