#!/bin/bash
dir=$1 bundle=$(from_home "$2") name=$3 out=$(from_home "$4")
enter "$dir"
exec 9>"$(git rev-parse --git-path hatch.lock)"
flock 9
base=refs/hatch/$name.base result=refs/hatch/$name.result
if ! git fetch -q "$bundle" "+refs/hatch/base:$base" "+refs/hatch/result:$result"; then
  echo "$top doesn't have the commit the agent started from; git fetch there, then collect again"
  exit 1
fi
ours=$(commit "$(worktree)" -m "Work before the merge")
status=0
git merge-tree --write-tree --name-only --no-messages --merge-base="$base" "$ours" "$result" >"$scratch/merged" || status=$?
[ "$status" -le 1 ] || exit "$status"
merged=$(head -n 1 "$scratch/merged")
if [ "$(git rev-parse "$ours^{tree}")" != "$merged" ]; then
  git diff --binary "$ours" "$merged" >"$scratch/patch"
  git apply --whitespace=nowarn "$scratch/patch"
fi
tail -n +2 "$scratch/merged" >"$out"
git update-ref -d "$base"
git update-ref -d "$result"
