import_thread() {
  local uuid='^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' into
  [[ $session =~ $uuid ]] || fail "a Claude Code session id is a UUID"
  thread=$(new_uuid)
  into=$HOME/.claude/projects/$(printf %s "$dir" | tr -c 'A-Za-z0-9' -)
  mkdir -p "$into"
  written=$into/$thread.jsonl
  jq -cR 'fromjson? | select(type == "object" and .type != "bridge-session")' "$1" |
    sed "s/$session/$thread/g" | keep "$written"
  [ -s "$written" ] || fail "the conversation that arrived is empty"
  { grep -Eo 'https://claude\.ai/code/session_[A-Za-z0-9_-]+' "$written" || true; } | sort -u | keep "$partial/links"
}
