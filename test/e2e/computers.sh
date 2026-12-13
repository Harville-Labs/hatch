# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Drives what an agent does for "connect me to my hatch workspace": create_workspace with only
# Remote Control, wait_workspace, then connect_computer from a computer with no key, whose answer alone gets it in.
# Then proves the gateway records the computer's last login and cuts its open session when its key expires or is
# disconnected.

prove_computers() {
  step "prove create, wait and connect_computer"
  if ! out=$(mcp "$work/client" create_workspace "{\"image\":\"$workspace_image\",\"remoteControl\":[\"claude\"]}" 2>&1); then
    fail "create_workspace with only Remote Control and an image: $out"
    return
  fi
  rc=$(printf "%s\n" "$out" | jq -r .name)
  echo "$rc" | grep -Eq '^ws-[a-z2-7]{6}$' && pass "create_workspace names the workspace it wasn't given a name for" ||
    fail "generated name: $rc"
  out=$(mcp "$work/client" wait_workspace "{\"name\":\"$rc\",\"timeout\":\"5m\"}" 2>&1)
  printf "%s\n" "$out" | jq -e '.ready == false and .remoteControl[0].harness == "claude" and
    .remoteControl[0].remoteControl == "waiting-login" and (.next | contains("claude isn'"'"'t signed in")) and
    (.workspace.sshConfig | length > 0)' >/dev/null &&
    pass "wait_workspace answers once claude is installed and waits for its owner's sign-in" || fail "wait_workspace: $out"

  computer=$work/computer
  mkdir -p "$computer/.ssh"
  ssh-keygen -q -t ed25519 -N '' -C e2e-laptop -f "$computer/.ssh/hatch_e2e"
  args=$(jq -nc --arg key "$(cat "$computer/.ssh/hatch_e2e.pub")" --arg file "$computer/.ssh/hatch_e2e" \
    '{computer: "e2e-laptop", publicKey: $key, identityFile: $file}')
  if ! out=$(mcp "$work/client" connect_computer "$args" 2>&1); then
    fail "connect_computer: $out"
    return
  fi
  printf "%s\n" "$out" | jq -r .sshConfig >"$computer/.ssh/config"
  printf "%s\n" "$out" | jq -e --arg rc "$rc" '.hosts | index($rc) != null' >/dev/null &&
    pass "connect_computer answers an ssh config entry for every workspace" || fail "connect_computer: $out"
  on_computer() {
    ssh -F "$computer/.ssh/config" -o HostName=127.0.0.1 -o Port="$port" -o BatchMode=yes \
      -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$work/known_hosts" "$rc" "$@"
  }
  from_computer() { on_computer true; }
  # open_session starts `sleep 300` over ssh in the background and waits until it runs; its pid is in $session.
  open_session() {
    on_computer 'echo up; exec sleep 300' </dev/null >"$work/session.out" 2>&1 &
    session=$!
    for _ in $(seq 30); do
      grep -qx up "$work/session.out" 2>/dev/null && return 0
      sleep 1
    done
    return 1
  }
  # cut_within waits up to $1 seconds for the session's ssh to exit.
  cut_within() {
    for _ in $(seq "$1"); do
      kill -0 "$session" 2>/dev/null || return 0
      sleep 1
    done
    kill "$session" 2>/dev/null
    return 1
  }
  expect_ok "a computer with only connect_computer's key and config reaches the workspace" from_computer
  kubectl -n "$namespace" get user ada -o json | jq -e '.spec.computers[] | select(.name == "e2e-laptop") |
    (.expiresAt | fromdateiso8601) - (.connectedAt | fromdateiso8601) == 2592000' >/dev/null &&
    pass "the computer's key expires 30 days after it connected" || fail "spec.computers: $(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.computers}')"

  fingerprint=$(ssh-keygen -lf "$computer/.ssh/hatch_e2e.pub" | awk '{print $2}')
  last_used=
  for _ in $(seq 15); do
    last_used=$(kubectl -n "$namespace" get user ada -o json | jq -r --arg fp "$fingerprint" '.status.keysLastUsed[$fp] // empty')
    [ -n "$last_used" ] && break
    sleep 1
  done
  [ -n "$last_used" ] && pass "the gateway records when the computer's key last logged in" ||
    fail "status.keysLastUsed: $(kubectl -n "$namespace" get user ada -o jsonpath='{.status}')"

  open_session && pass "a session from the computer stays open" || fail "a session from the computer: $(cat "$work/session.out")"
  index=$(kubectl -n "$namespace" get user ada -o json | jq '.spec.computers | map(.name) | index("e2e-laptop")')
  kubectl -n "$namespace" patch user ada --type=json \
    -p "[{\"op\":\"replace\",\"path\":\"/spec/computers/$index/expiresAt\",\"value\":\"2026-01-01T00:00:00Z\"}]" >/dev/null
  refused=
  for _ in $(seq 20); do
    if ! from_computer 2>/dev/null; then refused=1 && break; fi
    sleep 1
  done
  [ -n "$refused" ] && pass "the gateway refuses a computer's key after it expires" || fail "an expired computer's key still logs in"
  cut_within 75 && pass "the gateway ends the computer's open session after its key expires" ||
    fail "a session with an expired key stayed open over 75s"

  if ! out=$(mcp "$work/client" connect_computer "$args" 2>&1); then
    fail "connect_computer again: $out"
  fi
  expect_ok "connecting the computer again renews its key" from_computer
  open_session && pass "a session from the renewed computer stays open" || fail "a session from the renewed computer: $(cat "$work/session.out")"
  expect_mcp "disconnect_computer removes the computer" '"computer":"e2e-laptop"' "$work/client" disconnect_computer '{"computer":"e2e-laptop"}'
  cut_within 75 && pass "the gateway ends the computer's open session after it is disconnected" ||
    fail "a session with a disconnected key stayed open over 75s"
  kubectl -n "$namespace" get user ada -o json | jq -e '(.spec.computers // []) | length == 0' >/dev/null &&
    pass "nothing of the computer is left in the User" || fail "spec.computers: $(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.computers}')"
  mcp "$work/client" delete_workspace "{\"name\":\"$rc\",\"confirm\":\"$rc\"}" >/dev/null
}
