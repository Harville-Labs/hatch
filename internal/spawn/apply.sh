#!/bin/bash
dir=$1 bundle=$(from_home "$2") name=$3 out=$(from_home "$4")
enter "$dir"
exec 9>"$(git rev-parse --git-path hatch.lock)"
flock 9
base=refs/hatch/$name.base result=refs/hatch/$name.result collected=refs/hatch/$name.collected
if ! git fetch -q --no-auto-maintenance --no-recurse-submodules "$bundle" "+refs/hatch/base:$base" "+refs/hatch/result:$result"; then
  echo "$top doesn't have the commit the agent started from; git fetch there, then collect again"
  exit 1
fi
tree=$(worktree)
ours=$(commit "$tree" -m "Work before the merge")

merge() {
  local status=0
  git -c core.quotePath=false merge-tree --write-tree --name-only --no-messages --merge-base="$1" "$ours" "$result" >"$scratch/merged" || status=$?
  [ "$status" -le 1 ] || exit "$status"
  return "$status"
}

if ! merge "$base" && git rev-parse -q --verify "$collected" >/dev/null; then
  merge "$collected" || true
fi
merged=$(head -n 1 "$scratch/merged")
if [ "$tree" != "$merged" ]; then
  changes -p -U3 --binary --full-index "$tree" "$merged" >"$scratch/patch"
  git apply --whitespace=nowarn "$scratch/patch"
fi
{
  tail -n +2 "$scratch/merged"
  git -c core.quotePath=false diff-tree -r "$tree" "$merged" | sed -n -E 's/^:([0-9]+ 160000|160000 [0-9]+) [^\t]*\t//p'
} >"$out"
git update-ref "$collected" "$result"
git update-ref -d "$base"
git update-ref -d "$result"
