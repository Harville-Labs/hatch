#!/bin/bash
set -uo pipefail

backoff=${HATCH_SETUP_BACKOFF:-5}
tries_max=3

# shellcheck source=images/workspace/profile.sh
. /etc/profile.d/hatch.sh
state=$HOME/.local/state/hatch
work=$HOME/work
mkdir -p "$state" "$work"
exec > >(tee -a "$state/setup.log") 2>&1

exec 9>"$state/setup.lock"
if ! flock -n 9; then
  echo "hatch-setup: another hatch-setup is running in this workspace; wait for it to finish"
  exit 1
fi

report() {
  printf '%s\n' "$1" >"$state/setup.state.tmp" && mv -f "$state/setup.state.tmp" "$state/setup.state"
}

say() {
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) hatch-setup: $*"
}

export GIT_TERMINAL_PROMPT=0
export GIT_SSH_COMMAND="${GIT_SSH_COMMAND:-ssh} -o BatchMode=yes -o StrictHostKeyChecking=accept-new"

clone() {
  dest=$work/$HATCH_REPO_DIR
  [ -e "$dest/.git" ] && return 0
  if [ -n "$(ls -A "$dest" 2>/dev/null)" ]; then
    say "$dest exists and isn't a git clone; move it away, then run hatch-setup"
    return 1
  fi
  report cloning
  partial=$work/.$HATCH_REPO_DIR.hatch-clone
  for tries in $(seq "$tries_max"); do
    rm -rf "$partial"
    say "cloning $HATCH_REPO${HATCH_BRANCH:+ at $HATCH_BRANCH} into $dest (try $tries of $tries_max)"
    if git clone ${HATCH_BRANCH:+--branch "$HATCH_BRANCH"} -- "$HATCH_REPO" "$partial" </dev/null 9>&-; then
      rmdir "$dest" 2>/dev/null
      if ! mv -T "$partial" "$dest"; then
        rm -rf "$partial"
        say "could not move the clone to $dest; make sure it is an empty folder or absent, then run hatch-setup"
        return 1
      fi
      return 0
    fi
    [ "$tries" -lt "$tries_max" ] && sleep $((backoff << (tries - 1)))
  done
  rm -rf "$partial"
  say "could not clone $HATCH_REPO. A private repository needs GitHub or GitLab linked on the Account page of the hatch web app; run hatch-setup to try again"
  return 1
}

if [ -n "${HATCH_REPO:-}" ] && ! clone; then
  report clone-failed
  exit 1
fi

done_marker=$state/setup.done
if [ -n "${HATCH_SETUP:-}" ] && [ ! -e "$done_marker" ]; then
  report setting-up
  dir=$work
  [ -n "${HATCH_REPO:-}" ] && dir=$work/$HATCH_REPO_DIR
  say "running the setup command in $dir"
  if ! (cd "$dir" && bash -lc "$HATCH_SETUP" </dev/null 9>&-); then
    say "the setup command failed; run hatch-setup to try again"
    report setup-failed
    exit 1
  fi
  touch "$done_marker"
fi
say "ready"
report ready
