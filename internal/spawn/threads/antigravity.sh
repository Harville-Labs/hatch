export_thread() {
  session=${ANTIGRAVITY_CONVERSATION_ID:-}
  check_session "an Antigravity"
  local home=${ANTIGRAVITY_APP_DATA_DIR:-$HOME/.gemini/antigravity-cli}
  [ -f "$home/conversations/$session.db" ] || nothing_saved Antigravity
  command -v sqlite3 >/dev/null || fail "Antigravity keeps its conversations in SQLite, and sqlite3 isn't installed on this computer. Install it, $again."
  sqlite3 "$home/conversations/$session.db" ".backup '$1/thread.db'" 2>"$scratch/errors" || fail "sqlite3 couldn't copy this conversation: $(why)"
  if [ -d "$home/brain/$session" ]; then cp -RP "$home/brain/$session" "$1/brain"; fi
}

where_to_open() {
  open_link
}
