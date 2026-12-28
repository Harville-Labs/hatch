export_thread() {
  session=${GROK_SESSION_ID:-}
  check_session "a Grok Build"
  local found saved=""
  for found in "${GROK_HOME:-$HOME/.grok}"/sessions/*/"$session"; do
    if [ -f "$found/summary.json" ]; then saved=$found; fi
  done
  [ -n "$saved" ] || nothing_saved "Grok Build"
  cp -RP "$saved/." "$1"
  prompts=$(LC_ALL=C grep -E '"(role|type)": ?"user"' "$1/chat_history.jsonl" 2>/dev/null | LC_ALL=C grep -vc '"tool_result"' || true)
  find "$1" -name '*.lock' -type f -exec rm -f {} +
}

where_to_open() {
  open_terminal
}
