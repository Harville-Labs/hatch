move_container=hatch-move-smoke-$$
move_port=${HATCH_SMOKE_MOVE_PORT:-2229}
move_activity_port=${HATCH_SMOKE_MOVE_ACTIVITY_PORT:-8229}
moved_session=0b7c1c52-6f0e-4d0c-9a53-3f1f6a7f9a10
moved_state="\$HOME/.local/state/hatch/moved-claude-$moved_session"

start_moved() {
  docker run -d --name "$move_container" -p "127.0.0.1:$move_port:2222" -p "127.0.0.1:$move_activity_port:8222" \
    -v "$work/move/home:/home/hatch" -v "$work/sshd:/etc/hatch/sshd:ro" -v "$work/upstream:/etc/hatch/upstream:ro" \
    -e HATCH_REMOTE_CONTROL='claude codex opencode' "$image" >/dev/null
  for _ in $(seq 20); do
    if docker exec "$move_container" test -f "$host_key.pub" 2>/dev/null; then break; fi
    sleep 1
  done
}

move_here() {
  from=$1 link=$2
  shift 2
  {
    echo '{'
    cat internal/spawn/common.sh internal/spawn/work.sh internal/spawn/stays.sh "internal/spawn/threads/$from.sh" internal/spawn/move.sh
    printf 'exit 0\n} </dev/null\n'
  } | env -u CLAUDE_CONFIG_DIR -u CODEX_HOME -u GROK_HOME -u ANTIGRAVITY_APP_DATA_DIR -u T3CODE_THREAD_ID -u SCUTTLE_API_URL HOME="$work/move/laptop" PATH="$work/move/laptop/bin:$PATH" "$@" \
    /bin/bash -s -- "$from" hatch 127.0.0.1 "$move_port" \
    "$(docker exec "$move_container" cat "$host_key.pub" | cut -d' ' -f1,2)" "$work/move/laptop/app" "$link"
}

move_claude() {
  move_here claude https://claude.ai/code/ "CLAUDE_CODE_SESSION_ID=$moved_session"
}

in_moved() {
  docker exec "$move_container" sh -c "$1"
}

moved_eventually() {
  name=$1 script=$2
  for _ in $(seq 60); do
    if in_moved "$script" >/dev/null 2>&1; then
      pass "$name"
      return
    fi
    sleep 1
  done
  fail "$name: $(in_moved "tail -n 5 $moved_state.log; cat $moved_state.state" 2>&1)"
}

moved_report() {
  for _ in $(seq 60); do
    if curl -fsS "http://127.0.0.1:$move_activity_port/" | jq -e "$1" >/dev/null; then return; fi
    sleep 1
  done
  curl -fsS "http://127.0.0.1:$move_activity_port/"
  return 1
}

prove_move() {
  laptop=$work/move/laptop
  mkdir -p "$work/move/home/.local/bin" "$work/move/home/.claude" "$laptop/bin" "$laptop/.ssh" "$laptop/.claude/projects/-app"
  cat >"$work/move/home/.local/bin/claude" <<'CLAUDE'
#!/bin/sh
if [ "$1" = remote-control ]; then
  echo "https://claude.ai/code?environment=env_smoke"
  exec sleep 600
fi
jq -e --arg dir "$PWD" '.projects[$dir].hasTrustDialogAccepted' ~/.claude.json >/dev/null || exit 1
thread=$HOME/.claude/projects/$(pwd | tr -c 'A-Za-z0-9\n' -)/$2.jsonl
[ -s "$thread" ] || exit 1
printf '%s|%s|%s\n' "$PWD" "$2" "$*" >>~/moved-runs
echo "earlier: https://claude.ai/code/session_laptop"
[ -e ~/no-link ] || echo "/remote-control is active. Continue here, on your phone, or at https://claude.ai/code/session_moved"
seq 200
while ! [ -e ~/quit ]; do
  if [ -e ~/drive ]; then timeout 1 sh -c 'while :; do :; done'; else sleep 1; fi
done
CLAUDE
  chmod +x "$work/move/home/.local/bin/claude"
  for cli in claude codex opencode agy grok pi t3 scuttle; do
    printf '#!/bin/sh\necho "the smoke test started %s on this computer" >&2\nexit 97\n' "$cli" >"$laptop/bin/$cli"
    chmod +x "$laptop/bin/$cli"
  done
  printf 'Host hatch\n  HostName 127.0.0.1\n  IdentityFile %s\n' "$work/upstream_key" >"$laptop/.ssh/config"
  printf '%s\n' "{\"type\":\"user\",\"sessionId\":\"$moved_session\",\"message\":\"see https://claude.ai/code/session_laptop\"}" \
    >"$laptop/.claude/projects/-app/$moved_session.jsonl"
  (
    cd "$laptop"
    git init -q -b feat/smoke app
    cd app
    echo .env >.gitignore
    echo one >list
    git add -A
    git -c user.name=smoke -c user.email=smoke@localhost -c commit.gpgSign=false commit -qm first
    echo two >list
    echo new >untracked
    echo hunter2 >.env
  )
  docker run --rm -u 0 -v "$work:/w" --entrypoint chown "$image" -R 1000:1000 /w/move/home
  start_moved

  if move_claude >"$work/move/out" 2>&1; then pass "a session moves to a workspace whose claude isn't signed in yet"; else fail "a session moves to a workspace whose claude isn't signed in yet: $(cat "$work/move/out")"; fi
  expect_ok "it says so, and that the session starts by itself" grep -q "isn't signed in there yet. Once the owner signs in" "$work/move/out"
  in_moved 'echo {} >~/.claude/.credentials.json'
  moved_eventually "the moved session is connected once claude is signed in, though its link scrolled away" "grep -qx connected $moved_state.state"
  if move_claude >"$work/move/out" 2>&1 && grep -qx "Open it here: https://claude.ai/code/session_moved" "$work/move/out"; then
    pass "running the command again prints the moved session's link, not the one from before the move"
  else
    fail "running the command again prints the moved session's link, not the one from before the move: $(cat "$work/move/out")"
  fi
  expect_ok "a second run starts no second copy" in_moved \
    'test "$(wc -l <~/moved-runs)" = 1 && test "$(ls ~/work)" = app && test "$(tmux ls | grep -c ^moved-)" = 1 && test "$(pgrep -fc "[h]atch-remote-control claude claude-")" = 1'
  expect_ok "the first prompt tells the session where it is" in_moved \
    'grep -q "^/home/hatch/work/app|.*--no-chrome --remote-control hatch-app This conversation was moved from the computer .* to the hatch workspace hatch" ~/moved-runs'
  expect_ok "the unfinished work arrived, on its branch, without the ignored file" in_moved \
    'cd ~/work/app && test "$(git status --porcelain -b)" = "## feat/smoke
 M list
?? untracked" && ! test -e .env'
  expect_ok "the conversation is private and in no log" in_moved \
    'test "$(stat -c %a ~/.claude/projects/-home-hatch-work-app/*.jsonl)" = 600 && ! grep -rq session_laptop ~/.local/state/hatch/*.log'
  expect_ok "a moved session nobody drives lets the workspace go idle" moved_report '.inUse == null and .idleSeconds >= 10'
  in_moved 'touch ~/drive'
  expect_ok "a moved session that works keeps the workspace in use" moved_report '.inUse == ["remote-control"]'
  in_moved 'rm ~/drive'

  docker rm -f "$move_container" >/dev/null
  start_moved
  moved_eventually "the moved session resumes when a sleeping workspace wakes" "test \"\$(wc -l <~/moved-runs)\" = 2 && grep -qx connected $moved_state.state"
  expect_ok "it resumes the same conversation without the first prompt" in_moved \
    'test "$(cut -d"|" -f1,2 ~/moved-runs | sort -u | wc -l)" = 1 && tail -n 1 ~/moved-runs | grep -q -- "--remote-control hatch-app$"'
  in_moved 'touch ~/quit'
  moved_eventually "a moved session that was quit stays quit" "grep -qx ended $moved_state.state && ! tmux ls | grep -q ^moved-"
  in_moved "rm ~/quit ~/.local/state/hatch/moves/claude-$moved_session/ended && touch ~/no-link"
  docker exec -d "$move_container" hatch-remote-control claude "claude-$moved_session"
  moved_eventually "it runs again" 'test "$(wc -l <~/moved-runs)" = 3'
  sleep 15
  in_moved 'touch ~/quit'
  moved_eventually "a moved session whose link never showed stays quit too" "grep -qx ended $moved_state.state && test \"\$(wc -l <~/moved-runs)\" = 3"
  prove_moved_harnesses
  docker rm -f "$move_container" >/dev/null
}
