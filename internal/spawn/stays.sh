refuse_unfinished() {
  local found name way
  while IFS='|' read -r found name way; do
    [ -e "$(git rev-parse --git-path "$found")" ] || continue
    fail "$name is in progress in $top, and the workspace wouldn't get its state. Nothing was sent. $way Then run this command again."
  done <<'STATES'
rebase-merge|A rebase|Finish it with "git rebase --continue", or drop it with "git rebase --abort" if its result isn't needed.
rebase-apply/applying|A git am|Finish it with "git am --continue", or drop it with "git am --abort" if the patches aren't needed.
rebase-apply|A rebase|Finish it with "git rebase --continue", or drop it with "git rebase --abort" if its result isn't needed.
MERGE_HEAD|A merge|Finish it with "git merge --continue", or drop it with "git merge --abort" if its result isn't needed.
CHERRY_PICK_HEAD|A cherry-pick|Finish it with "git cherry-pick --continue", or drop it with "git cherry-pick --abort" if its result isn't needed.
REVERT_HEAD|A revert|Finish it with "git revert --continue", or drop it with "git revert --abort" if its result isn't needed.
sequencer/todo|A cherry-pick or revert|Finish it with "git cherry-pick --continue" or "git revert --continue"; "git status" says which.
BISECT_LOG|A bisect|Note what "git bisect log" says, and end it with "git bisect reset".
STATES
}

refuse_conflicts() {
  local files
  files=$(git -c core.quotePath=false diff --name-only --diff-filter=U | listed)
  [ -z "$files" ] || fail "$top has conflicts that aren't resolved: $files. Nothing was sent. Resolve them, mark each file with git add, then run this command again."
}

submodules() {
  git config -f .gitmodules --get-regexp '\.path$' 2>/dev/null | cut -d' ' -f2- || true
}

links() {
  git -c core.quotePath=false ls-files -s | grep '^160000 ' | cut -f2- || true
}

refuse_nested() {
  local untracked linked path ignore="" fix=""
  untracked=$(git -c core.quotePath=false ls-files --others --exclude-standard | sed -n 's|/$||p')
  submodules >"$scratch/submodules"
  linked=$(links | { grep -vxF -f "$scratch/submodules" || true; } | while IFS= read -r path; do
    if [ -e "$path/.git" ]; then echo "$path"; fi
  done)
  [ -n "$untracked$linked" ] || return 0
  while IFS= read -r path; do
    if [ -n "$path" ]; then fix="${fix}git rm --cached -- $(quoted "$path") && "; fi
  done <<<"$linked"
  while IFS= read -r path; do
    if [ -n "$path" ]; then ignore="$ignore $(quoted "/$path/")"; fi
  done <<<"$untracked"$'\n'"$linked"
  echo "$top contains git repositories that aren't submodules, and their files wouldn't go along: $(printf '%s\n' "$untracked" "$linked" | sed -n 's|.$|&/|p' | listed). Nothing was sent."
  echo "If the work needs one, commit and push it from there, and clone it in the workspace after the move. To move without them, which deletes nothing, run: ${fix}printf '%s\\n'$ignore >>$(quoted "$(cd "$(git rev-parse --git-common-dir)" && pwd)/info/exclude")"
  fail "Then run this command again."
}

quoted() {
  printf "'%s'" "$(printf %s "$1" | sed "s/'/'\\\\''/g")"
}

listed() {
  LC_ALL=C tr -d '\000-\011\013-\037\177' | awk -v most=20 '
    NR <= most { printf "%s%s", (NR > 1 ? ", " : ""), $0 }
    END { if (NR > most) printf " and %d more", NR - most }'
}

ignored() {
  git ls-files -z --others --ignored --exclude-standard | tr '\n\0' ' \n' |
    LC_ALL=C grep -vE '(^|/)(node_modules|\.pnpm-store|\.venv|venv|site-packages|\.tox|Pods|\.gradle|\.terraform)/' |
    LC_ALL=C sed -E 's#^((.*/)?[^/]*(secret|credential)[^/]*/).*#\1#' |
    LC_ALL=C grep -E '/$|(^|/)(\.env[^/]*|\.dev\.vars|\.npmrc|[^/]*\.(pem|key|tfvars|local)|[^/]*(secret|credential)[^/]*)$' |
    LC_ALL=C sort -u || true
}

unpushed_branches() {
  git rev-list --branches --not --remotes ${head:+"$head"} >"$scratch/unpushed"
  git for-each-ref --format='%(objectname) %(refname:short)' refs/heads |
    awk 'NR == FNR { unpushed[$1]; next } $1 in unpushed { print $2 }' "$scratch/unpushed" -
}

lfs_files() {
  GIT_INDEX_FILE=$scratch/index git -c core.quotePath=false grep --cached -l -e '^version https://git-lfs' -- ':(attr:filter=lfs)' || true
}

skipped_changes() {
  local index=$scratch/unskipped
  git ls-files -v | LC_ALL=C sed -n 's/^[a-zS] //p' >"$scratch/skipped"
  [ -s "$scratch/skipped" ] || return 0
  cp -p "$(git rev-parse --git-path index)" "$index"
  GIT_INDEX_FILE=$index git update-index --no-assume-unchanged --stdin <"$scratch/skipped"
  GIT_INDEX_FILE=$index git update-index --no-skip-worktree --stdin <"$scratch/skipped"
  GIT_INDEX_FILE=$index git update-index -q --refresh >/dev/null || true
  GIT_INDEX_FILE=$index git -c core.quotePath=false diff-files --name-only --diff-filter=MT
}

stay() {
  local kind=$1 names=$2 note=$3 count
  [ -n "$names" ] || return 0
  count=$(printf '%s\n' "$names" | wc -l | tr -d ' ')
  notes+=("${note//COUNT/$count}")
  stays="${stays}left $kind $count $(printf '%s\n' "$names" | sed -n 1,20p | LC_ALL=C tr -c 'A-Za-z0-9._/@+\n-' - | cut -c1-120 | paste -sd' ' -)"$'\n'
}

find_what_stays() {
  local names
  names=$(git stash list --format=%gd)
  stay stash "$names" "Not moved: stashes (COUNT). \"git stash list\" shows them."
  names=$(unpushed_branches)
  stay branch "$names" "Not moved: branches with commits that are on no remote: $(listed <<<"$names")"
  names=$(lfs_files)
  stay lfs "$names" "Not moved: the content of Git LFS files, which are pointers there until \"git lfs pull\" fetches what was pushed: $(listed <<<"$names")"
  names=$(skipped_changes)
  stay skipped "$names" "Not moved: changes in files that git is told to skip (skip-worktree or assume-unchanged): $(listed <<<"$names")"
  names=$(ignored)
  stay ignored "$names" "Not moved, because git ignores them: $(listed <<<"$names")"
  names=$(submodules)
  stay submodule "$names" "Submodules are empty there until \"git submodule update --init --recursive\" runs: $(listed <<<"$names")"
}
