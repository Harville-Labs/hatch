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
