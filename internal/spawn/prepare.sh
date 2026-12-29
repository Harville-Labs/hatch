#!/bin/bash
dir=$1 start=$2 bundle=$3 branch=$4 setup=$5
mkdir -p "$dir"
cd -- "$dir" || exit 1
if [ -n "$start" ]; then
  if ! [ -e .git ]; then
    if [ "${#start}" -eq 64 ]; then git init -q --object-format=sha256; else git init -q; fi
  fi
  if [ -f "$bundle" ]; then
    for needed in $(LC_ALL=C sed -n -e '/^$/q' -e 's/^-\([0-9a-f]*\).*/\1/p' "$bundle"); do
      git cat-file -e "$needed^{commit}" 2>/dev/null || git fetch -q --no-auto-maintenance --no-recurse-submodules origin "$needed"
    done
    git fetch -q --no-auto-maintenance --no-recurse-submodules "$bundle" '+refs/hatch/*:refs/hatch/*'
  elif ! git cat-file -e "$start^{commit}" 2>/dev/null; then
    git fetch -q --no-auto-maintenance --no-recurse-submodules origin "$start"
  fi
  git checkout -q -f -B "$branch" "$start"
elif [ -n "$branch" ]; then
  git checkout -q "$branch" -- 2>/dev/null || git checkout -q --no-track -b "$branch" origin/HEAD
fi
if [ -e .git ] && head=$(git rev-parse -q --verify 'HEAD^{commit}'); then
  git update-ref refs/hatch/start "$head"
fi
if [ -n "$setup" ]; then
  bash -lc "$setup" </dev/null
fi
if [ -e .git ] && git rev-parse -q --verify 'HEAD^{commit}' >/dev/null; then
  tree=$(worktree)
  base=$(commit "$tree" -p HEAD -m "Ready to start")
  git update-ref refs/hatch/base "$base"
fi
