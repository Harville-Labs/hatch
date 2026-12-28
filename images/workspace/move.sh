#!/bin/bash
set -euo pipefail
LC_ALL=C

state=$HOME/.local/state/hatch
moves=$state/moves
max_thread=$((256 << 20))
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

here() {
  [ -e "$moves/$key/dir" ] && ! [ -e "$moves/$key/ended" ]
}

answer() {
  local current="" link
  env -u LC_ALL nohup hatch-remote-control "$harness" "$key" </dev/null >/dev/null 2>&1 9>&- &
  for _ in $(seq "$link_wait"); do
    current=$(cat "$state/moved-$key.state" 2>/dev/null || true)
    case $current in connected | waiting-login | install-failed | failed) break ;; esac
    sleep 1
  done
  echo "state ${current:-starting}"
  echo "dir $(cat "$moves/$key/dir")"
  if [ "$current" = connected ]; then
    link=$(cat "$state/moved-$key.url" 2>/dev/null || true)
    echo "link $link"
  fi
}

number() {
  [[ $2 =~ ^[0-9]{1,10}$ ]] && [ "$2" -le "$3" ] || fail "the size of the $1 isn't a number up to $(($3 >> 20)) MiB, the most that can move"
}

read_header() {
  harness="" session="" computer="" workspace="" project="" branch="" head="" start="" origin="" thread_size="" work_size=0
  local line value
  for _ in $(seq 16); do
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
    thread) thread_size=$value ;;
    work) work_size=$value ;;
    *) fail "this workspace's image is older than the command; sleep_workspace, then wake_workspace, moves it to hatch's latest image" ;;
    esac
  done
  fail "the header is too long"
}

check_header() {
  local commit='^([0-9a-f]{40}|[0-9a-f]{64})$'
  known
  number conversation "$thread_size" "$max_thread"
  number "repository's history" "$work_size" "$max_work"
  [[ $computer =~ ^[A-Za-z0-9._-]{1,64}$ ]] || fail "the computer's name isn't valid"
  [[ $workspace =~ ^[a-z0-9-]{1,63}$ ]] || fail "the workspace's name isn't valid"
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
  git init -q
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

prompt() {
  local arrived="No files came with it, because the directory wasn't a git repository."
  if [ "$work_size" -gt 0 ]; then
    arrived="The git repository is there with its unpushed commits and uncommitted changes. Files git ignores, such as .env files, installed packages and build output, didn't come with it."
  fi
  cat <<EOF
This conversation was moved from the computer $computer to the hatch workspace $workspace, and you are now running there. Your working directory is now $dir. $arrived Other paths, servers and background processes from before the move are gone, and commands now run on Linux. The command that moved the conversation shows as interrupted, but it succeeded: don't run it again. Continue the work that was in progress. If nothing was, say in one sentence that you are ready.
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
  written="" dir="" thread=""
  partial=$(mktemp -d "$moves/.partial.XXXXXX")
  trap 'rm -rf "$partial" ${dir:+"$dir"} ${written:+"$written"}' EXIT
  take "$thread_size" "$partial/arrived"
  [ "$work_size" -eq 0 ] || take "$work_size" "$partial/work.bundle"
  make_dir
  [ "$work_size" -eq 0 ] || restore_work "$partial/work.bundle"
  import_thread "$partial/arrived"
  rm -f "$partial/arrived" "$partial/work.bundle"
  echo "$harness" >"$partial/harness"
  echo "$thread" >"$partial/thread"
  echo "$dir" >"$partial/dir"
  echo "$workspace-${dir##*/}" >"$partial/name"
  prompt >"$partial/prompt"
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
*) fail "usage: hatch-move find <harness> <session>, or hatch-move receive with a moved conversation on stdin" ;;
esac
