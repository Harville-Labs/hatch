import_thread() {
  local home=$HOME/.gemini/antigravity-cli
  [ -s "$files/thread.db" ] || fail "the conversation that arrived is empty"
  first_move
  thread=$session
  python3 -I "$threads/antigravity.py" "$files/thread.db" "$dir" || fail "the conversation that arrived isn't one of Antigravity's"
  mkdir -p "$home/conversations" "$home/brain"
  unclaimed "$home/conversations/$session.db"
  unclaimed "$home/brain/$session"
  keep "$home/conversations/$session.db" <"$files/thread.db"
  if [ -d "$files/brain" ]; then (umask 077 && cp -R "$files/brain" "$home/brain/$session"); fi
}

resume_thread() {
  exec agy --remote-control -r "$thread" ${1:+-i "$1"}
}

thread_logs() {
  printf '%s\n' "$HOME/.gemini/antigravity-cli/conversations/$thread.db"{-wal,}
}
