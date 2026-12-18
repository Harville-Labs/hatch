# shellcheck shell=sh disable=SC2015,SC2016,SC2154 # workspace-smoke.sh sets the variables this file reads, then sources it; single-quoted strings are scripts for the container's shell; pass never fails, so `a && pass || fail` is an if-else
# Sourced by workspace-smoke.sh. Runs hatch-setup the way a workspace with a repo and setup command starts it: it
# clones a branch into ~/work once, runs the setup command there until it succeeds once, reports each state for
# hatch-activity, and reports a clone that fails without leaving a half-made folder.

setup_run() {
  home=$1
  shift
  docker run --rm -u 1000:1000 -v "$work/setup/$home:/home/hatch" -v "$work/setup/upstream:/srv/upstream:ro" \
    -e HATCH_REPO_DIR=app -e HATCH_SETUP_BACKOFF=0 "$@" --entrypoint hatch-setup "$image"
}

setup_touch() {
  docker run --rm -u 1000:1000 -v "$work/setup:/w" --entrypoint touch "$image" "/w/$1"
}

setup_state() {
  cat "$work/setup/$1/.local/state/hatch/setup.state"
}

prove_setup() {
  mkdir -p "$work/setup/upstream" "$work/setup/ok" "$work/setup/missing" "$work/setup/failing" "$work/setup/background" "$work/setup/taken/work/app"
  : >"$work/setup/taken/work/app/notes"
  docker run --rm -u 0 -v "$work/setup:/w" --entrypoint sh "$image" -c '
    git init -q -b main /tmp/app && cd /tmp/app &&
    git -c user.name=smoke -c user.email=smoke@example.com commit -q --allow-empty -m first &&
    git checkout -q -b feature && touch feature-only &&
    git add feature-only && git -c user.name=smoke -c user.email=smoke@example.com commit -q -m feature &&
    git clone -q --bare /tmp/app /w/upstream/app.git && chown -R 1000:1000 /w/upstream /w/ok /w/missing /w/failing /w/background /w/taken'
  repo="-e HATCH_REPO=/srv/upstream/app.git -e HATCH_BRANCH=feature"

  # shellcheck disable=SC2086 # $repo is a word list of docker options
  expect_ok "hatch-setup clones the branch into ~/work and runs the setup command there" \
    setup_run ok $repo -e 'HATCH_SETUP=pwd >>~/setup-runs'
  [ -f "$work/setup/ok/work/app/feature-only" ] && [ "$(cat "$work/setup/ok/setup-runs")" = /home/hatch/work/app ] &&
    [ "$(setup_state ok)" = ready ] && pass "the clone has the branch, the command ran in it, and the state is ready" ||
    fail "after the first run: state $(setup_state ok), runs '$(cat "$work/setup/ok/setup-runs" 2>&1)'"
  setup_touch ok/work/app/local-change
  # shellcheck disable=SC2086 # $repo is a word list of docker options
  setup_run ok $repo -e 'HATCH_SETUP=pwd >>~/setup-runs' >/dev/null 2>&1
  [ -f "$work/setup/ok/work/app/local-change" ] && [ "$(wc -l <"$work/setup/ok/setup-runs")" -eq 1 ] &&
    [ "$(setup_state ok)" = ready ] && pass "a second start keeps the clone and doesn't run the command again" ||
    fail "a second start recloned or reran: $(wc -l <"$work/setup/ok/setup-runs") runs"
  grep -q 'hatch-setup: ready' "$work/setup/ok/.local/state/hatch/setup.log" && pass "hatch-setup logs to setup.log" ||
    fail "setup.log lacks hatch-setup's lines"

  if out=$(setup_run missing -e HATCH_REPO=/srv/upstream/missing.git 2>&1); then
    fail "a repository that can't be cloned exits 0"
  else
    [ "$(setup_state missing)" = clone-failed ] && [ -z "$(ls -A "$work/setup/missing/work")" ] &&
      echo "$out" | grep -q 'Account page' && pass "a failed clone reports clone-failed, names the fix and leaves no folder" ||
      fail "a failed clone: state $(setup_state missing), work $(ls -A "$work/setup/missing/work"), output $out"
  fi

  # shellcheck disable=SC2086 # $repo is a word list of docker options
  if setup_run failing $repo -e 'HATCH_SETUP=test -f ~/allowed' >/dev/null 2>&1; then
    fail "a failing setup command exits 0"
  else
    [ "$(setup_state failing)" = setup-failed ] && pass "a failing setup command reports setup-failed" ||
      fail "a failing setup command reports $(setup_state failing)"
  fi
  setup_touch failing/allowed
  # shellcheck disable=SC2086 # $repo is a word list of docker options
  setup_run failing $repo -e 'HATCH_SETUP=test -f ~/allowed' >/dev/null 2>&1 && [ "$(setup_state failing)" = ready ] &&
    pass "the setup command runs again on the next start until it succeeds" || fail "a fixed setup command reports $(setup_state failing)"

  out=$(docker run --rm -u 1000:1000 -v "$work/setup/background:/home/hatch" -e HATCH_SETUP='sleep 30 & false' \
    --entrypoint sh "$image" -c 'hatch-setup; hatch-setup' 2>&1 || true)
  echo "$out" | grep -q 'another hatch-setup' &&
    fail "a process the setup command leaves running holds hatch-setup's lock: $out" ||
    pass "a process the setup command leaves running doesn't block the next hatch-setup"

  # shellcheck disable=SC2086 # $repo is a word list of docker options
  if setup_run taken $repo >/dev/null 2>&1; then
    fail "a folder in the clone's place exits 0"
  else
    [ "$(setup_state taken)" = clone-failed ] && [ -f "$work/setup/taken/work/app/notes" ] &&
      pass "a folder that isn't a clone is left alone and reported as clone-failed" ||
      fail "a folder in the clone's place: state $(setup_state taken)"
  fi
}
