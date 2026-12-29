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
  if [ "$(git config --type=bool core.sparseCheckout)" = true ]; then
    GIT_INDEX_FILE=$index git add -A --sparse || return 1
  else
    GIT_INDEX_FILE=$index git add -A || return 1
  fi
  GIT_INDEX_FILE=$index git write-tree
}

changes() {
  git diff-tree -r --no-textconv --no-ext-diff --no-color --src-prefix=a/ --dst-prefix=b/ "$@"
}

whole_submodules() {
  [ -f .gitmodules ] || return 0
  if ! git submodule --quiet foreach --recursive \
    'if [ -n "$(git status --porcelain)$(git rev-list -n 1 HEAD --not --remotes)" ]; then echo "$displaypath"; exit 1; fi' \
    2>/dev/null >"$scratch/submodule"; then
    echo "submodule $(cat "$scratch/submodule") has changes that exist only on this machine; commit and push them from there, then try again"
    exit 1
  fi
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
