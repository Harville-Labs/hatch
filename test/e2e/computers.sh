# shellcheck shell=sh
# Sourced by run.sh. Drives what an agent does for "connect me to my hatch workspace": create_workspace with only
# Remote Control, wait_workspace, then connect_computer from a computer with no key, whose answer alone gets it in.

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
  from_computer() {
    ssh -F "$computer/.ssh/config" -o HostName=127.0.0.1 -o Port="$port" -o BatchMode=yes \
      -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$work/known_hosts" "$rc" true
  }
  expect_ok "a computer with only connect_computer's key and config reaches the workspace" from_computer
  kubectl -n "$namespace" get user ada -o json | jq -e '.spec.computers[] | select(.name == "e2e-laptop") |
    (.expiresAt | fromdateiso8601) - (.connectedAt | fromdateiso8601) == 2592000' >/dev/null &&
    pass "the computer's key expires 30 days after it connected" || fail "spec.computers: $(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.computers}')"

  index=$(kubectl -n "$namespace" get user ada -o json | jq '.spec.computers | map(.name) | index("e2e-laptop")')
  kubectl -n "$namespace" patch user ada --type=json \
    -p "[{\"op\":\"replace\",\"path\":\"/spec/computers/$index/expiresAt\",\"value\":\"2026-01-01T00:00:00Z\"}]" >/dev/null
  refused=
  for _ in $(seq 20); do
    if ! from_computer 2>/dev/null; then refused=1 && break; fi
    sleep 1
  done
  [ -n "$refused" ] && pass "the gateway refuses a computer's key after it expires" || fail "an expired computer's key still logs in"
  expect_mcp "disconnect_computer removes the computer" '"computer":"e2e-laptop"' "$work/client" disconnect_computer '{"computer":"e2e-laptop"}'
  kubectl -n "$namespace" get user ada -o json | jq -e '(.spec.computers // []) | length == 0' >/dev/null &&
    pass "nothing of the computer is left in the User" || fail "spec.computers: $(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.computers}')"
  mcp "$work/client" delete_workspace "{\"name\":\"$rc\",\"confirm\":\"$rc\"}" >/dev/null
}
