export_thread() {
  session=${GROK_SESSION_ID:-}
  check_session "a Grok Build"
  local found saved=""
  for found in "${GROK_HOME:-$HOME/.grok}"/sessions/*/"$session"; do
    if [ -f "$found/summary.json" ]; then saved=$found; fi
  done
  [ -n "$saved" ] || nothing_saved "Grok Build"
  cp -RP "$saved/." "$1"
  find "$1" -name '*.lock' -type f -exec rm -f {} +
}

where_to_open() {
  open_terminal
}
