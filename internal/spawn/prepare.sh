#!/bin/bash
dir=$1 start=$2 bundle=$3 branch=$4 setup=$5
mkdir -p "$dir"
cd -- "$dir" || exit 1
if [ -n "$start" ]; then
  [ -e .git ] || git init -q
  if [ -f "$bundle" ]; then
    git fetch -q "$bundle" '+refs/hatch/*:refs/hatch/*'
  elif ! git cat-file -e "$start^{commit}" 2>/dev/null; then
    git fetch -q origin "$start"
  fi
  git checkout -q -f -B "$branch" "$start"
fi
if [ -n "$setup" ]; then
  bash -lc "$setup" </dev/null
fi
if [ -e .git ] && git rev-parse -q --verify 'HEAD^{commit}' >/dev/null; then
  git update-ref refs/hatch/base "$(commit "$(worktree)" -p HEAD -m "Ready to start")"
fi
