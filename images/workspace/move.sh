#!/bin/bash
set -euo pipefail
LC_ALL=C

state=$HOME/.local/state/hatch
moves=$state/moves
max_thread=$((1 << 30))
max_files=4096
max_work=$((2 << 30))
threads=${HATCH_THREADS:-/usr/local/lib/hatch/threads}
link_wait=${HATCH_MOVE_WAIT:-180}

fail() {
  echo "hatch-move: $*" >&2
  exit 1
}

new_uuid() {
  od -An -tx1 -N16 /dev/urandom | tr -d ' \n' |
    sed -E 's/^(.{8})(.{4}).(.{3}).(.{3})(.{12})$/\1-\2-4\3-a\4-\5/'
}

keep() {
  (umask 077 && cat >"$1")
}

known() {
  [[ $harness =~ ^[a-z][a-z0-9]{0,31}$ ]] && [ -f "$threads/$harness.sh" ] ||
    fail "this workspace's image can't take a conversation from that harness; sleep_workspace, then wake_workspace, moves it to hatch's latest image"
  [[ $session =~ ^[A-Za-z0-9_-]{8,128}$ ]] || fail "the session id must be 8 to 128 letters, digits, '-' or '_'"
  key=$harness-$session
  . "$threads/$harness.sh"
}

first_move() {
  [ ! -e "$moves/$key/ended" ] ||
    fail "this conversation moved here before and was quit here; resume it here over SSH, or call move_session without workspace to move this copy to a new one"
}

unclaimed() {
  [ ! -e "$1" ] || fail "this workspace already has this conversation; call move_session without workspace to move this copy to a new one"
  written+=("$1")
}

delivered() {
  local log
  [ -s "$1/prompt" ] || return 0
  while IFS= read -r log; do
    if [ -f "$log" ] && LC_ALL=C grep -qaF "you are now running there. Your working directory is now $dir." "$log"; then
      rm -f "$1/prompt"
      return 0
    fi
  done < <(if declare -F thread_logs >/dev/null; then thread_logs; fi)
  return 1
}

here() {
  [ -e "$moves/$key/dir" ] && ! [ -e "$moves/$key/ended" ]
}

answer() {
  local current="" link name=""
  echo "mark $(cat "$moves/$key/mark")"
  echo "prompts $(cat "$moves/$key/prompts")"
  if ! [ -e "$moves/$key/harness" ]; then
    echo "state arrived"
    echo "dir $(cat "$moves/$key/dir")"
    return
  fi
  env -u LC_ALL nohup hatch-remote-control "$harness" "$key" </dev/null >/dev/null 2>&1 9>&- &
  for _ in $(seq "$link_wait"); do
    current=$(cat "$state/moved-$key.state" 2>/dev/null || true)
    case $current in
    connected | waiting-login | waiting-owner | install-failed | failed) break ;;
    esac
    sleep 1
  done
  echo "state ${current:-starting}"
  echo "dir $(cat "$moves/$key/dir")"
  if declare -F current_name >/dev/null; then name=$(current_name || true); fi
  echo "name ${name:-$(cat "$moves/$key/name")}"
  echo "machine $(cat "$state/remote-control-$harness.name" 2>/dev/null || true)"
  if [ "$current" = connected ]; then
    link=$(cat "$state/moved-$key.url" 2>/dev/null || true)
    echo "link $link"
  fi
}

number() {
  [[ $2 =~ ^[0-9]{1,10}$ ]] && [ "$2" -le "$3" ] || fail "the size of the $1 isn't a number up to $(($3 >> 20)) MiB, the most that can move"
}

read_header() {
  harness="" session="" computer="" workspace="" project="" branch="" head="" start="" origin="" mark="" prompts=0 work_size=0 thread_size=0
  sizes=() names=() stays=()
  local line value
  for _ in $(seq $((max_files + 32))); do
    IFS= read -r -t 120 -n 4096 line || fail "the connection ended before everything arrived; run the command again"
    [ -n "$line" ] || return 0
    value=${line#* }
    case ${line%% *} in
    harness) harness=$value ;;
    session) session=$value ;;
    computer) computer=$value ;;
    workspace) workspace=$value ;;
    project) project=$value ;;
    branch) branch=$value ;;
    head) head=$value ;;
    start) start=$value ;;
    origin) origin=$value ;;
    mark) mark=$value ;;
    prompts) prompts=$value ;;
    left) stays+=("$value") ;;
    file) sizes+=("${value%% *}") names+=("${value#* }") ;;
    work) work_size=$value ;;
    *) fail "this workspace's image is older than the command; sleep_workspace, then wake_workspace, moves it to hatch's latest image" ;;
    esac
  done
  fail "the conversation has more than $max_files files, the most that can move"
}

check_header() {
  local commit='^([0-9a-f]{40}|[0-9a-f]{64})$'
  known
  local n
  for n in ${sizes[@]+"${!sizes[@]}"}; do
    number conversation "${sizes[n]}" "$max_thread"
    thread_size=$((thread_size + 10#${sizes[n]}))
    [[ ${names[n]} =~ ^[^/]+(/[^/]+){0,8}$ && /${names[n]}/ != */../* && /${names[n]}/ != */./* ]] || fail "a file of the conversation has a name that isn't a relative path"
  done
  number conversation "$thread_size" "$max_thread"
  number "repository's history" "$work_size" "$max_work"
  [[ $computer =~ ^[A-Za-z0-9._-]{1,64}$ ]] || fail "the computer's name isn't valid"
  [[ $workspace =~ ^[a-z0-9-]{1,63}$ ]] || fail "the workspace's name isn't valid"
  [[ $mark =~ ^(none|[0-9a-f]{40}|[0-9a-f]{64})$ ]] || fail "the mark of the work isn't valid"
  [[ $prompts =~ ^[0-9]{1,9}$ ]] || fail "the number of messages isn't valid"
  local kinds='^(stash|branch|lfs|skipped|ignored|submodule-work|submodule) [0-9]{1,9}( [A-Za-z0-9._/@+-]{1,120}){1,20}$'
  for n in ${stays[@]+"${!stays[@]}"}; do
    [[ $n -lt 7 && ${stays[n]} =~ $kinds ]] || fail "the list of what stayed behind isn't valid"
  done
  project=$(printf %s "$project" | tr -c 'A-Za-z0-9._-' - | sed 's/^[.-]*//' | cut -c1-64)
  project=${project:-project}
  [ "$work_size" -gt 0 ] || return 0
  [[ $start =~ $commit ]] || fail "the commit to start from isn't valid"
  [ -z "$head" ] || [[ $head =~ $commit ]] || fail "the branch's commit isn't valid"
  [ -z "$branch" ] || git check-ref-format --branch "$branch" >/dev/null 2>&1 || fail "the branch's name isn't valid"
  [ -z "$origin" ] || [[ $origin =~ ^((https?|ssh)://[^[:space:]]+|[A-Za-z0-9._][A-Za-z0-9._-]*@[A-Za-z0-9._-]+:[^[:space:]]+)$ ]] ||
    fail "origin isn't an https, http or SSH URL"
}

take() {
  head -c "$1" >"$2"
  [ "$(wc -c <"$2")" -eq "$1" ] || fail "the connection ended before everything arrived; run the command again"
}

make_dir() {
  local n=1
  mkdir -p "$HOME/work"
  dir=$HOME/work/$project
  until mkdir "$dir" 2>/dev/null; do
    n=$((n + 1))
    [ "$n" -lt 1000 ] || fail "$HOME/work can't hold another $project"
    dir=$HOME/work/$project-$n
  done
  dir=$(cd "$dir" && pwd -P)
}

restore_work() (
  cd "$dir"
  export GIT_LFS_SKIP_SMUDGE=1
  if [ "${#start}" -eq 64 ]; then git init -q --object-format=sha256; else git init -q; fi
  git fetch -q --no-auto-maintenance --no-recurse-submodules "$1" '+refs/hatch/*:refs/hatch/*'
  git checkout -q -f --detach "$start"
  if [ -z "$head" ]; then
    git symbolic-ref HEAD "refs/heads/${branch:-main}"
    git read-tree --empty
  else
    [ -z "$branch" ] || git checkout -q -B "$branch"
    git reset -q "$head"
  fi
  git for-each-ref --format='delete %(refname)' refs/hatch | git update-ref --stdin
  [ -z "$origin" ] || git remote add origin "$origin"
)

what_stayed() {
  local stay kind count listed stayed="" submodules=""
  for stay in ${stays[@]+"${stays[@]}"}; do
    read -r kind count listed <<<"$stay"
    set -- $listed
    listed=${listed// /, }
    if [ "$count" -gt $# ]; then listed="$listed and $((count - $#)) more"; fi
    case $kind in
    stash) stayed="$stayed; stashes ($count)" ;;
    branch) stayed="$stayed; branches with commits on no remote: $listed" ;;
    lfs) stayed="$stayed; the content of Git LFS files, which are pointers here until you install git-lfs and run \"git lfs pull\", which fetches only what was pushed: $listed" ;;
    skipped) stayed="$stayed; changes in files that git was told to skip: $listed" ;;
    ignored) stayed="$stayed; files that git ignores: $listed" ;;
    submodule-work) stayed="$stayed; stashes, or branches with commits that are on no remote, in submodules: $listed" ;;
    submodule) submodules=" Submodules are empty here until you run \"git submodule update --init --recursive\": $listed." ;;
    esac
  done
  [ -z "$stayed" ] || printf ' %s' "These stayed on $computer: ${stayed#; }. If the work needs one of them, tell the owner."
  printf %s "$submodules"
}

prompt() {
  local titled="" arrived="No files came with it, because git doesn't track that directory."
  if [ "$work_size" -gt 0 ]; then
    arrived="The git repository is there with its unpushed commits and uncommitted changes. Files git ignores, such as .env files, installed packages and build output, didn't come with it.$(what_stayed)"
  fi
  if [ "$name" != "$workspace-${dir##*/}" ]; then titled=", \"$name\","; fi
  cat <<EOF
This conversation$titled was moved from the computer $computer to the hatch workspace $workspace, and you are now running there. Your working directory is now $dir. $arrived Other paths, servers and background processes from before the move are gone, and commands now run on Linux. The command that moved the conversation shows as interrupted, but it succeeded: don't run it again, and don't move the conversation again. Continue the work that was in progress. If nothing was, say in one sentence that you are ready.
EOF
}

receive() {
  read_header
  check_header
  mkdir -p "$moves"
  chmod 700 "$moves"
  exec 9>"$moves/.lock"
  flock -w 600 9 || fail "another move into this workspace is still running; run the command again later"
  here || import
  flock -u 9
  answer
}

import() {
  written=() dir="" thread=""
  partial=$(mktemp -d "$moves/.partial.XXXXXX")
  trap 'rm -rf "$partial" ${dir:+"$dir"} ${written[@]+"${written[@]}"}' EXIT
  files=$partial/files
  mkdir "$files"
  local n
  for n in ${sizes[@]+"${!sizes[@]}"}; do
    mkdir -p "$(dirname "$files/${names[n]}")"
    take "${sizes[n]}" "$files/${names[n]}"
  done
  [ "$work_size" -eq 0 ] || take "$work_size" "$partial/work.bundle"
  make_dir
  [ "$work_size" -eq 0 ] || restore_work "$partial/work.bundle"
  name=$workspace-${dir##*/}
  import_thread
  rm -rf "$files" "$partial/work.bundle"
  [ -z "$thread" ] || echo "$harness" >"$partial/harness"
  echo "$thread" >"$partial/thread"
  echo "$dir" >"$partial/dir"
  echo "$mark" >"$partial/mark"
  echo "$prompts" >"$partial/prompts"
  printf %s "$name" | tr '\000-\037\177' ' ' | cut -c1-120 >"$partial/name"
  prompt | tr '\000-\011\013-\037\177' ' ' >"$partial/prompt"
  rm -rf "${moves:?}/$key" "$state/moved-$key".*
  mv "$partial" "$moves/$key"
  trap - EXIT
}

case ${1:-} in
find)
  harness=${2:-} session=${3:-}
  known
  if here; then answer; else echo "state new"; fi
  ;;
receive) receive ;;
delivered)
  harness=${2:-} session=${3:-}
  known
  thread=$(cat "$moves/$key/thread") dir=$(cat "$moves/$key/dir")
  delivered "$moves/$key"
  ;;
resume)
  harness=${2:-} session=${3:-}
  known
  move=$moves/$key
  thread=$(cat "$move/thread") name=$(cat "$move/name") dir=$(cat "$move/dir")
  if ! delivered "$move"; then resume_thread "$(cat "$move/prompt")"; else resume_thread; fi
  ;;
*) fail "usage: hatch-move find <harness> <session>, or hatch-move receive with a moved conversation on stdin" ;;
esac
