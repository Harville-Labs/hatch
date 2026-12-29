pack_work() {
  whole_submodules
  tree=$(worktree)
  if head=$(git rev-parse -q --verify 'HEAD^{commit}'); then
    start=$head
    if [ "$(git rev-parse "$head^{tree}")" != "$tree" ]; then
      start=$(commit "$tree" -p "$head" -m "Uncommitted work handed to $1")
    fi
  else
    start=$(commit "$tree" -m "Work handed to $1")
  fi
  git update-ref "refs/hatch/$1" "$start"
  origin=$(git remote get-url origin 2>/dev/null | sed -E -e 's#^(https?://)[^/]*@#\1#' -e 's#^(ssh://[^/:@]*):[^/]*@#\1@#' || true)
  case $origin in
  https://* | http://* | ssh://* | *@*:*) ;;
  *) origin="" ;;
  esac
}

need_whole_history() {
  if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
    echo "$top is a shallow clone, and the new machine can't get the rest of its history; run git fetch --unshallow there, then try again"
    exit 1
  fi
}
