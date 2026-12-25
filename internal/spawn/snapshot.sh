#!/bin/bash
dir=$1 out=$(from_home "$2") name=$3
enter "$dir"
mkdir -p "$out"
rm -f "$out/work.bundle"
whole_submodules
tree=$(worktree)
if head=$(git rev-parse -q --verify 'HEAD^{commit}'); then
  start=$head
  if [ "$(git rev-parse "$head^{tree}")" != "$tree" ]; then
    start=$(commit "$tree" -p "$head" -m "Uncommitted work handed to $name")
  fi
else
  start=$(commit "$tree" -m "Work handed to $name")
fi
git update-ref "refs/hatch/$name" "$start"
origin=$(git remote get-url origin 2>/dev/null | sed -E 's#^(https?://)[^/@]*@#\1#' || true)
have=(--not --remotes=origin)
case $origin in
https://* | http://* | ssh://* | *@*:*) ;;
*)
  origin=""
  have=()
  if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
    echo "$top is a shallow clone of a repository the new machine can't reach; run git fetch --unshallow there, then try again"
    exit 1
  fi
  ;;
esac
if [ -n "$(git rev-list -n 1 "$start" "${have[@]}")" ]; then
  git bundle create -q "$out/work.bundle" "refs/hatch/$name" "${have[@]}"
fi
printf '%s\n' "$start" "$top" "$origin" >"$out/info"
