import_thread() {
  local into
  [ "$(head -n 1 "$files/thread.jsonl" 2>/dev/null | jq -r 'select(.type == "session").id' 2>/dev/null)" = "$session" ] ||
    fail "the conversation that arrived isn't a Pi session"
  first_move
  into=$HOME/.pi/agent/sessions/--$(printf %s "${dir#/}" | tr / -)--
  thread=$into/$(date -u +%Y-%m-%dT%H-%M-%S-000Z)_$session.jsonl
  mkdir -p "$into"
  written+=("$thread")
  jq -cR --arg dir "$dir" 'fromjson? | if .type == "session" then .cwd = $dir else . end' "$files/thread.jsonl" | keep "$thread"
  { jq -r 'select(.type == "model_change").provider // empty' "$thread" | tail -n 1 | grep -Ex '[A-Za-z0-9._-]{1,64}' || true; } >"$partial/provider"
}

resume_thread() {
  exec pi --approve --session "$thread" "$@"
}
