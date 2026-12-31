reconnect() {
  curl -fsS -X POST -H 'Authorization: Bearer smoke-signin' -d "$2" "http://127.0.0.1:$signin_port/$1/reconnect" |
    jq -e --arg want "$3" '.outcome == $want' >/dev/null
}

runs() {
  client -i "$work/upstream_key" hatch@127.0.0.1 "wc -l <~/$1-runs"
}

prove_reconnect() {
  t3_runs=$(runs t3)
  scuttle_runs=$(runs scuttle)
  expect_ok "the sign-in server refuses a reconnect without its token" sh -c \
    "test \"\$(curl -s -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:$signin_port/t3/reconnect)\" = 401"
  expect_ok "a connected harness reconnects on request" reconnect t3 '{}' reconnecting
  eventually "its command runs again within seconds" 5 "test \"\$(wc -l <~/t3-runs)\" -eq $((t3_runs + 1))"
  eventually "it reports connected again" 25 'grep -qx connected ~/.local/state/hatch/remote-control-t3.state'
  expect_ok "another harness's session keeps running" client -i "$work/upstream_key" hatch@127.0.0.1 \
    "test \"\$(wc -l <~/scuttle-runs)\" -eq $scuttle_runs && grep -qx connected ~/.local/state/hatch/remote-control-scuttle.state"

  client -i "$work/upstream_key" hatch@127.0.0.1 'touch ~/t3-drive'
  expect_ok "the harness's agent works" report_shows '.inUse == ["remote-control"]'
  expect_ok "a harness whose agent works isn't restarted" reconnect t3 '{}' busy
  expect_ok "an idle one next to it is" reconnect scuttle '{}' reconnecting
  eventually "the idle one connects again" 25 \
    "test \"\$(wc -l <~/scuttle-runs)\" -eq $((scuttle_runs + 1)) && grep -qx connected ~/.local/state/hatch/remote-control-scuttle.state"
  expect_ok "the working one ran on" client -i "$work/upstream_key" hatch@127.0.0.1 "test \"\$(wc -l <~/t3-runs)\" -eq $((t3_runs + 1))"
  expect_ok "a forced reconnect restarts the working one" reconnect t3 '{"force":true}' reconnecting
  client -i "$work/upstream_key" hatch@127.0.0.1 'rm ~/t3-drive'
  eventually "the forced one connects again" 25 \
    "test \"\$(wc -l <~/t3-runs)\" -eq $((t3_runs + 2)) && grep -qx connected ~/.local/state/hatch/remote-control-t3.state"
}

codex_becomes() {
  client -i "$work/upstream_key" hatch@127.0.0.1 'cat >~/.local/bin/codex.new && chmod +x ~/.local/bin/codex.new && mv ~/.local/bin/codex.new ~/.local/bin/codex' <<CODEX
#!/bin/sh
echo run >>"\$HOME/codex-tries"
$1
CODEX
}

prove_failures() {
  codex_log=.local/state/hatch/remote-control-codex.log
  codex_becomes 'echo "Pairing code: SMOKE-1234"
echo "https://chatgpt.com/pair/SmokePairLink"
echo "Error: connect ECONNREFUSED 127.0.0.1:9"
exit 69'
  client -i "$work/upstream_key" hatch@127.0.0.1 'echo {} >~/.codex/auth.json'
  eventually "codex reports failed once its session ends before connecting three times in a row" 90 \
    "grep -qx failed ~/.local/state/hatch/remote-control-codex.state && grep -q 'ended before codex connected (3 in a row)' ~/$codex_log"
  expect_ok "the sign-in server says why it failed" signins \
    '.harnesses[] | select(.harness == "codex") | .remoteControlMessage == "Error: connect ECONNREFUSED 127.0.0.1:9"'
  expect_ok "a code or link the harness printed before it stopped reaches no state file, log or sign-in status" sh -c \
    "! docker exec $container grep -rqE 'SMOKE-1234|SmokePairLink' /home/hatch/.local/state/hatch &&
     ! curl -fsS -H 'Authorization: Bearer smoke-signin' http://127.0.0.1:$signin_port/ | grep -qE 'SMOKE-1234|SmokePairLink'"
  eventually "each try waits twice as long as the one before" 45 \
    "grep -q '(1 in a row).* in 2 seconds' ~/$codex_log && grep -q '(2 in a row).* in 4 seconds' ~/$codex_log &&
     grep -q '(3 in a row).* in 8 seconds' ~/$codex_log && grep -q '(4 in a row).* in 16 seconds' ~/$codex_log"
  expect_ok "no session is left over while it waits" client -i "$work/upstream_key" hatch@127.0.0.1 \
    '! tmux has-session -t =remote-control-codex 2>/dev/null && test "$(wc -w <~/.local/state/hatch/remote-control-codex.pids)" -eq 1'
  codex_becomes 'echo "This machine is available for remote control as smoke-box."
sleep 600'
  tries=$(client -i "$work/upstream_key" hatch@127.0.0.1 'wc -l <~/codex-tries')
  expect_ok "a harness that waits for its next try reconnects on request" reconnect codex '{}' reconnecting
  eventually "the reconnect ends the wait" 3 "test \"\$(wc -l <~/codex-tries)\" -gt $tries"
  eventually "the reason is gone once it connects" 25 \
    'grep -qx connected ~/.local/state/hatch/remote-control-codex.state && ! test -e ~/.local/state/hatch/remote-control-codex.reason'
}
