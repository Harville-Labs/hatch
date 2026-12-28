export_thread() {
  session=${PI_SESSION_ID:-}
  check_session "a Pi"
  [ -f "${PI_SESSION_FILE:-}" ] || nothing_saved Pi
  prompts=$(LC_ALL=C grep -c '"role":"user"' "$PI_SESSION_FILE" || true)
  cp "$PI_SESSION_FILE" "$1/thread.jsonl"
}

where_to_open() {
  open_terminal
}
