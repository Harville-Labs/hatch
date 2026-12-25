#!/bin/bash
set -euo pipefail
export GIT_TERMINAL_PROMPT=0
home=$PWD
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

from_home() {
  case $1 in
  /*) echo "$1" ;;
  \~) echo "$home" ;;
  \~/*) echo "$home/${1#\~/}" ;;
  *) echo "$home/$1" ;;
  esac
}

worktree() {
  local index=$scratch/index
  cp -p "$(git rev-parse --git-path index)" "$index" 2>/dev/null || true
  GIT_INDEX_FILE=$index git add -A
  GIT_INDEX_FILE=$index git write-tree
}

commit() {
  git -c user.name=hatch -c user.email=hatch@localhost -c commit.gpgSign=false commit-tree "$@"
}

enter() {
  if ! cd -- "$(from_home "$1")" 2>/dev/null || ! top=$(git rev-parse --show-toplevel 2>/dev/null); then
    echo "$1 isn't a git repository"
    exit 1
  fi
  cd -- "$top"
}
