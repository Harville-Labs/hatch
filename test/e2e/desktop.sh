# shellcheck shell=sh disable=SC2154,SC2016 # run.sh sets the variables this file reads, then sources it; single-quoted strings are commands for the workspace's shell
# Sourced by run.sh after isolation.sh and mcp.sh. Proves the desktop workspace in
# examples/workspace-desktop.yaml: the display alone doesn't keep it awake, VNC listens only on loopback
# and is reached through an SSH port forward, only the hatch API reaches its screenshot port, every
# action of hatch-computer works on real X clients (xev logs the events it gets, xterm saves what is typed
# into it), and screenshot_workspace returns the screen to the owner and to no one else.

desktop=dev-desktop

desktop_ssh() {
  # shellcheck disable=SC2086 # $ssh_opts is a word list of ssh options
  ssh $ssh_opts -p "$port" -i "$work/client" "$desktop@127.0.0.1" "$@"
}

# computer calls the computer tool of hatch-computer, run in the workspace over ssh as a stdio MCP server.
computer() {
  # shellcheck disable=SC2086 # $ssh_opts is a word list of ssh options
  "$work/mcp" computer "$1" -- ssh $ssh_opts -T -p "$port" -i "$work/client" "$desktop@127.0.0.1" hatch-computer
}

expect_computer() {
  name=$1
  pattern=$2
  if out=$(computer "$3" 2>&1) && echo "$out" | grep -q "$pattern"; then pass "$name"; else fail "$name: $out"; fi
}

# png_size prints a PNG's width and height from its header.
png_size() {
  od -An -tu1 -j16 -N8 "$1" 2>/dev/null | awk 'NF { printf "%dx%d\n", $1*16777216 + $2*65536 + $3*256 + $4, $5*16777216 + $6*65536 + $7*256 + $8; exit }'
}

# events counts the X events xev logged: events ButtonPress 'button 1,'.
events() {
  desktop_ssh "awk -v kind='$1' -v detail='$2' '\$1 == kind { e = 1; next } e && index(\$0, detail) { n++; e = 0 } /^\$/ { e = 0 } END { print n + 0 }' ~/xev.log"
}

expect_events() {
  name=$1
  want=$2
  got=$(events "$3" "$4" 2>&1 || true)
  [ "$got" = "$want" ] && pass "$name" || fail "$name: xev logged $got, want $want"
}

window_origin() {
  desktop_ssh "xwininfo -name $1 | awk '/Absolute upper-left X/ { x = \$NF } /Absolute upper-left Y/ { y = \$NF } END { print x \",\" y }'"
}

listens_off_loopback() {
  kubectl -n "$namespace" exec "$desktop" -c workspace -- cat /proc/net/tcp /proc/net/tcp6 |
    awk -v port="$1" '$4 == "0A" { split($2, a, ":"); if (a[2] == port && a[1] != "0100007F" && a[1] != "00000000000000000000000001000000") found = 1 } END { exit !found }'
}

# start_desktop applies examples/workspace-desktop.yaml with this run's images and waits until it is ready.
start_desktop() {
  sed -e "s#ghcr.io/harville-labs/hatch/workspace:latest#$workspace_image#" -e "s#ghcr.io/harville-labs/hatch/desktop:latest#$desktop_image#" \
    -e '/runtimeClassName: kata/d' examples/workspace-desktop.yaml | kubectl -n "$namespace" apply -f - >/dev/null
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$desktop" --timeout=180s >/dev/null
}

prove_desktop() {
  step "prove a desktop workspace"
  if ! start_desktop; then
    fail "the desktop workspace becomes ready"
    kubectl -n "$namespace" logs "$desktop" -c desktop --tail=50 >&2 || true
    return
  fi
  pass "admission admits the unprivileged desktop sidecar under runc"

  sleep 25
  idle_seconds=$(kubectl -n "$namespace" exec "$desktop" -c workspace -- curl -fsS localhost:8222/ | sed 's/.*"idleSeconds":\([0-9]*\).*/\1/' || true)
  [ "${idle_seconds:-0}" -ge 15 ] && pass "a running desktop alone doesn't keep the workspace awake" ||
    fail "a running desktop alone doesn't keep the workspace awake: idle ${idle_seconds:-unknown}s"

  desktop_ip=$(kubectl -n "$namespace" get pod "$desktop" -o jsonpath='{.status.podIP}')
  for p in 5900 6080 8223; do
    expect_unreachable control "the desktop's port $p" "$desktop_ip" "$p"
    expect_unreachable "$workspace" "the desktop's port $p from another workspace" "$desktop_ip" "$p"
  done
  for p in 170C 17C0; do
    if listens_off_loopback "$p"; then fail "VNC port 0x$p listens only on loopback"; else pass "VNC port 0x$p listens only on loopback"; fi
  done
  desktop_ssh -N -L 15900:localhost:5900 -L 16080:localhost:6080 &
  tunnel=$!
  sleep 3
  banner=$(bash -c 'exec 3<>/dev/tcp/127.0.0.1/15900 && head -c 3 <&3' 2>/dev/null || true)
  [ "$banner" = RFB ] && pass "VNC answers through an SSH port forward" || fail "VNC answers through an SSH port forward: got '$banner'"
  expect_ok "noVNC answers through an SSH port forward" curl -fsS -o /dev/null http://127.0.0.1:16080/vnc.html
  kill "$tunnel" 2>/dev/null
  wait "$tunnel" 2>/dev/null || true

  step "prove every hatch-computer action on real X clients"
  expect_ok "an app started over ssh opens on the desktop" desktop_ssh \
    'nohup xev -geometry 400x300+100+100 -name probe -event mouse -event keyboard >~/xev.log 2>&1 </dev/null & for i in $(seq 50); do xwininfo -name probe >/dev/null 2>&1 && exit; sleep 0.2; done; exit 1'
  shot=$work/desktop-computer.png
  if HATCH_MCP_IMAGE=$shot computer '{"action":"screenshot"}' >/dev/null && [ "$(png_size "$shot")" = 1280x800 ]; then
    pass "screenshot returns the 1280x800 screen"
  else
    fail "screenshot returns the 1280x800 screen: got $(png_size "$shot")"
  fi
  if HATCH_MCP_IMAGE=$shot computer '{"action":"zoom","region":[100,100,500,420]}' >/dev/null && [ "$(png_size "$shot")" = 400x320 ]; then
    pass "zoom returns the region"
  else
    fail "zoom returns the region: got $(png_size "$shot")"
  fi
  expect_computer "mouse_move moves the pointer" "done" '{"action":"mouse_move","coordinate":[300,250]}'
  expect_computer "cursor_position reports it" '"x":300,"y":250' '{"action":"cursor_position"}'
  for action in left_click right_click middle_click double_click triple_click; do
    expect_computer "$action" "done" "{\"action\":\"$action\",\"coordinate\":[300,250]}"
  done
  for direction in up down left right; do
    expect_computer "scroll $direction" "done" "{\"action\":\"scroll\",\"coordinate\":[300,250],\"scroll_direction\":\"$direction\",\"scroll_amount\":2}"
  done
  expect_computer "left_mouse_down" "done" '{"action":"left_mouse_down"}'
  expect_computer "left_mouse_up" "done" '{"action":"left_mouse_up"}'
  expect_computer "key presses a chord" "done" '{"action":"key","text":"ctrl+shift+t"}'
  expect_computer "hold_key holds a key" "done" '{"action":"hold_key","text":"alt","duration":1}'
  expect_computer "type types text" "done" '{"action":"type","text":"hatch"}'
  expect_computer "wait waits" "done" '{"action":"wait","duration":0.5}'
  sleep 1
  expect_events "left, double, triple clicks and the held button press button 1 seven times" 7 ButtonPress 'button 1,'
  expect_events "the held button is released" 7 ButtonRelease 'button 1,'
  expect_events "right_click presses button 3" 1 ButtonPress 'button 3,'
  expect_events "middle_click presses button 2" 1 ButtonPress 'button 2,'
  expect_events "scroll up presses wheel button 4 twice" 2 ButtonPress 'button 4,'
  expect_events "scroll down presses wheel button 5 twice" 2 ButtonPress 'button 5,'
  expect_events "scroll left presses wheel button 6 twice" 2 ButtonPress 'button 6,'
  expect_events "scroll right presses wheel button 7 twice" 2 ButtonPress 'button 7,'
  expect_events "the chord presses Control" 1 KeyPress 'Control_L'
  expect_events "the chord presses Shift" 1 KeyPress 'Shift_L'
  expect_events "the chord presses T with Shift held" 1 KeyPress ', T)'
  expect_events "hold_key presses Alt" 1 KeyPress 'Alt_L'
  held=$(desktop_ssh "awk '/^Key(Press|Release)/ { k = \$1 } k && /Alt_L/ { t[k] = prev } { if (match(\$0, /time [0-9]+/)) prev = substr(\$0, RSTART + 5, RLENGTH - 5) } END { print t[\"KeyRelease\"] - t[\"KeyPress\"] }' ~/xev.log" || true)
  [ "${held:-0}" -ge 900 ] && pass "hold_key holds Alt for its duration" || fail "hold_key holds Alt for its duration: held ${held:-unknown}ms"
  typed=$(for k in h a t c; do printf '%s' "$(events KeyPress ", $k)")"; done)
  [ "$typed" = 2111 ] && pass "type sends each character" || fail "type sends each character: h a t c counted $typed"

  before=$(window_origin probe || true)
  expect_computer "left_click_drag drags a window by its title bar" "done" \
    '{"action":"left_click_drag","start_coordinate":[300,110],"coordinate":[500,310]}'
  sleep 1
  after=$(window_origin probe || true)
  [ -n "$before" ] && [ "$before" != "$after" ] && [ "${after%,*}" -eq $((${before%,*} + 200)) ] && [ "${after#*,}" -eq $((${before#*,} + 200)) ] &&
    pass "the dragged window moved by the drag" || fail "the dragged window moved by the drag: $before to $after"

  expect_ok "a text editor opens on the desktop" desktop_ssh \
    'rm -f ~/typed.txt; nohup xterm -geometry 60x8+700+500 -title editor -e sh -c "cat >~/typed.txt" >/dev/null 2>&1 </dev/null & for i in $(seq 50); do xwininfo -name editor >/dev/null 2>&1 && exit; sleep 0.2; done; exit 1'
  HATCH_MCP_IMAGE=$work/editor-before.png computer '{"action":"zoom","region":[700,500,1100,620]}' >/dev/null || true
  expect_computer "left_click focuses the editor" "done" '{"action":"left_click","coordinate":[900,560]}'
  expect_computer "type types into the editor" "done" '{"action":"type","text":"Typed by hatch-computer: 42!"}'
  expect_computer "key presses Return" "done" '{"action":"key","text":"Return"}'
  HATCH_MCP_IMAGE=$work/editor-after.png computer '{"action":"zoom","region":[700,500,1100,620]}' >/dev/null || true
  expect_computer "a ctrl+d chord ends the input" "done" '{"action":"key","text":"ctrl+d"}'
  sleep 1
  saved=$(desktop_ssh 'cat ~/typed.txt' 2>&1 || true)
  [ "$saved" = "Typed by hatch-computer: 42!" ] && pass "the editor saved exactly what was typed" || fail "the editor saved '$saved'"
  if [ -s "$work/editor-after.png" ] && ! cmp -s "$work/editor-before.png" "$work/editor-after.png"; then
    pass "a screenshot shows the typed text"
  else
    fail "a screenshot shows the typed text: the editor's region didn't change"
  fi

  step "prove screenshot_workspace"
  shot=${HATCH_E2E_DESKTOP_SHOT:-$work/desktop-api.png}
  desktop_ssh 'nohup xterm -geometry 70x12+60+460 -title hatch -e sh -c "echo hatch desktop: $(uname -n); echo; ls ~; exec sleep 600" >/dev/null 2>&1 </dev/null &' || true
  sleep 2
  if HATCH_MCP_IMAGE=$shot mcp "$work/client" screenshot_workspace "{\"name\":\"$desktop\"}" >/dev/null && [ "$(png_size "$shot")" = 1280x800 ]; then
    pass "screenshot_workspace returns the owner's desktop"
  else
    fail "screenshot_workspace returns the owner's desktop: got $(png_size "$shot")"
  fi
  expect_mcp_refused "screenshot_workspace hides another User's desktop" 'no workspace with that name' \
    "$work/other" screenshot_workspace "{\"name\":\"$desktop\"}"
  expect_mcp_refused "screenshot_workspace explains a workspace without a desktop" 'has no desktop' \
    "$work/client" screenshot_workspace "{\"name\":\"$workspace\"}"

  kubectl -n "$namespace" delete sandbox "$desktop" --wait >/dev/null
}
