export_thread() {
  session=${CLAUDE_CODE_SESSION_ID:-}
  check_session "a Claude Code"
  local file="" found boundary
  for found in "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$session.jsonl"; do
    if [ -f "$found" ]; then file=$found; fi
  done
  [ -n "$file" ] || nothing_saved "Claude Code"
  prompts=$(LC_ALL=C grep -E '"type":"(user|queued_command)"' "$file" |
    LC_ALL=C grep -vcE '"type":"(tool_result|progress)"|"(isMeta|isCompactSummary|isSidechain)":true|"(kind|commandMode)":"task-notification"|\[Request interrupted by user' || true)
  boundary=$(LC_ALL=C grep -n '"subtype":"compact_boundary"' "$file" | tail -n 1 | cut -d: -f1 || true)
  tail -n "+${boundary:-1}" "$file" >"$1/thread.jsonl"
}

where_to_open() {
  open_link
}
