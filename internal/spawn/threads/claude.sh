export_thread() {
  session=${CLAUDE_CODE_SESSION_ID:-}
  case $session in
  "" | *[!0-9a-f-]*) fail "this shell isn't inside a Claude Code session; run the command from the session you want to move" ;;
  esac
  local file="" found boundary
  for found in "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$session.jsonl"; do
    if [ -f "$found" ]; then file=$found; fi
  done
  [ -n "$file" ] || fail "Claude Code has no transcript of this session on this computer, so there is nothing to move"
  boundary=$(LC_ALL=C grep -n '"subtype":"compact_boundary"' "$file" | tail -n 1 | cut -d: -f1 || true)
  tail -n "+${boundary:-1}" "$file" >"$1"
}
