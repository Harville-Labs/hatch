moved_uuid=01a2be9c-15cf-7952-9e61-d88a39fd8aa7
moved_oc=ses_d415f99cdffe5WNS27FDhJ8RIT

expect_move() {
  name=$1 want=$2
  shift 2
  if move_here "$@" >"$work/move/out" 2>&1 && grep -qF "$want" "$work/move/out"; then
    pass "$name"
  else
    fail "$name: $(cat "$work/move/out"); want $want"
  fi
}

stand_in() {
  docker exec -i "$move_container" sh -c "cat >~/.local/bin/$1 && chmod +x ~/.local/bin/$1"
}

harness_threads() {
  mkdir -p "$laptop/bin" "$laptop/.codex/sessions/2026/12/28" "$laptop/.grok/sessions/app/$moved_uuid" "$laptop/.gemini/antigravity-cli/conversations"
  echo "{\"ordinal\":0,\"type\":\"session_meta\",\"payload\":{\"id\":\"$moved_uuid\",\"cwd\":\"/app\"}}" \
    >"$laptop/.codex/sessions/2026/12/28/rollout-2026-12-28T10-00-00-$moved_uuid.jsonl"
  printf '#!/bin/sh\necho %s\n' "'{\"info\":{\"id\":\"$moved_oc\",\"title\":\"Fix the parser\"}}'" >"$laptop/bin/opencode"
  chmod +x "$laptop/bin/opencode"
  printf '%s\n' "{\"type\":\"session\",\"id\":\"$moved_uuid\",\"cwd\":\"/app\"}" '{"type":"model_change","provider":"openai"}' >"$laptop/pi.jsonl"
  echo "{\"info\":{\"id\":\"$moved_uuid\",\"cwd\":\"/app\"}}" >"$laptop/.grok/sessions/app/$moved_uuid/summary.json"
  sqlite3 "$laptop/.gemini/antigravity-cli/conversations/$moved_uuid.db" \
    "create table trajectory_metadata_blob (id text, data blob); insert into trajectory_metadata_blob values ('main', x'0a0d0a0b66696c653a2f2f2f617070');"
}

harness_stand_ins() {
  stand_in codex <<'CODEX'
#!/bin/sh
if [ "$1" = remote-control ]; then
  sleep 3
  mkdir -p /tmp/codex-rc-1 && : >/tmp/codex-rc-1/rc.sock
  echo "This machine is available for remote control as smoke-box."
  exec sleep 600
fi
echo "codex $*" >>~/moved-harnesses
echo "{\"id\":\"$2\",\"thread_name\":\"Named there\"}" >>~/.codex/session_index.jsonl
exec sleep 600
CODEX
  stand_in opencode <<'OPENCODE'
#!/bin/sh
case "$1 $2" in
"service status") echo http://127.0.0.1:1 ;;
"service get") echo '{"remote":true}' ;;
"auth list") echo smoke ;;
"serve --service")
  echo "server listening on http://127.0.0.1:1"
  exec sleep 600
  ;;
"session import") echo "opencode import $5" >>~/moved-harnesses ;;
-s*)
  echo "opencode $*" >>~/moved-harnesses
  exec sleep 600
  ;;
esac
OPENCODE
  stand_in pi <<'PI'
#!/bin/sh
if [ "$1 $2" = "auth check" ]; then
  [ -e ~/pi-key ]
  exit
fi
echo "pi $*" >>~/moved-harnesses
exec sleep 600
PI
  stand_in grok <<'GROK'
#!/bin/sh
echo "grok $*" >>~/moved-harnesses
echo "Choose a sign-in method"
until [ -e ~/grok-in ]; do sleep 1; done
clear
echo "Shift+Tab:mode"
exec sleep 600
GROK
  stand_in agy <<'AGY'
#!/bin/sh
[ "$1" = login ] && exit 0
echo "agy $*" >>~/moved-harnesses
echo "enter Confirm"
until [ -e ~/agy-ok ]; do sleep 1; done
clear
echo "Remote control: https://antigravity.google.com/r/smoke?p=c%2F$3"
exec sleep 600
AGY
  in_moved 'mkdir -p ~/.codex && echo {} >~/.codex/auth.json && : >~/moved-harnesses'
}

prove_moved_harnesses() {
  harness_threads
  harness_stand_ins
  docker rm -f "$move_container" >/dev/null
  start_moved
  attach="ssh -t -i $work/upstream_key -p $move_port hatch@127.0.0.1 tmux attach -t moved"

  expect_move "a Codex session moves and says which machine and conversation to choose" \
    'choose the machine smoke-box, then the conversation "Named there"' codex "" "CODEX_THREAD_ID=$moved_uuid"
  expect_ok "it resumes on Remote Control's server with the first prompt" \
    in_moved "grep -q '^codex resume $moved_uuid --remote unix:///tmp/codex-rc-1/rc.sock -C /home/hatch/work/app-2 This conversation was moved' ~/moved-harnesses"
  in_moved 'mkdir /tmp/codex-rc-2 && : >/tmp/codex-rc-2/rc.sock'
  moved_eventually "it follows Remote Control to a new server, without the first prompt" \
    "grep -Eq '^codex resume $moved_uuid --remote unix:///tmp/codex-rc-2/rc.sock -C [^ ]+\$' ~/moved-harnesses"

  expect_move "an OpenCode session moves and says which session to choose" \
    'the session "Fix the parser"' opencode "" "OPENCODE_SESSION_ID=$moved_oc" "PATH=$laptop/bin:$PATH"
  expect_ok "it is imported into its directory before it resumes" in_moved \
    "grep -A1 '^opencode import /home/hatch/work/app' ~/moved-harnesses | tail -n 1 | grep -q '^opencode -s $moved_oc --prompt This conversation, .Fix the parser., was moved'"

  expect_move "a Pi session waits for its provider's key" "isn't signed in there yet" pi "" "PI_SESSION_ID=$moved_uuid" "PI_SESSION_FILE=$laptop/pi.jsonl"
  in_moved 'touch ~/pi-key'
  moved_eventually "it starts once the provider is ready" "grep -qx connected ~/.local/state/hatch/moved-pi-$moved_uuid.state"
  expect_move "moving it again says how to open its terminal" "$attach-pi-$moved_uuid" pi "" "PI_SESSION_ID=$moved_uuid" "PI_SESSION_FILE=$laptop/pi.jsonl"

  expect_move "a Grok Build session leaves the sign-in to its owner" "Only the owner can answer it" grok "" "GROK_SESSION_ID=$moved_uuid"
  in_moved 'touch ~/grok-in'
  moved_eventually "it is connected once the owner signed in" "grep -qx connected ~/.local/state/hatch/moved-grok-$moved_uuid.state"

  expect_move "an Antigravity session leaves its first questions to its owner" "Only the owner can answer it" \
    antigravity https://antigravity.google.com/ "ANTIGRAVITY_CONVERSATION_ID=$moved_uuid"
  in_moved 'touch ~/agy-ok'
  moved_eventually "it is connected once the owner answered them" "grep -qx connected ~/.local/state/hatch/moved-antigravity-$moved_uuid.state"
  expect_move "moving it again prints its link" "Open it here: https://antigravity.google.com/r/smoke?p=c%2F$moved_uuid" \
    antigravity https://antigravity.google.com/ "ANTIGRAVITY_CONVERSATION_ID=$moved_uuid"

  expect_move "Scuttle gets the repository alone" "Sent: the repository is now in workspace hatch, in /home/hatch/work/app" scuttle ""
  expect_ok "each harness's session started once" \
    in_moved 'test "$(grep -c "This conversation.* was moved from" ~/moved-harnesses)" = 5 && test "$(tmux ls | grep -c "^moved-")" = 5'
}
