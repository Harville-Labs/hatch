export_thread() {
  session=${CODEX_THREAD_ID:-}
  check_session "a Codex"
  local home=${CODEX_HOME:-$HOME/.codex} id=$session file part
  for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16; do
    file=$(find "$home/sessions" -type f -name "rollout-*-$id.jsonl" 2>/dev/null | head -n 1)
    [ -n "$file" ] || nothing_saved Codex
    part=$1/${file#"$home/sessions/"}
    mkdir -p "$(dirname "$part")"
    cp "$file" "$part"
    if [ "$id" = "$session" ]; then
      prompts=$(LC_ALL=C grep -c '"type":"item_completed".*"item":{"type":"UserMessage"' "$file" || true)
      if [ "$prompts" -eq 0 ]; then prompts=$(LC_ALL=C grep -c '"type":"user_message"' "$file" || true); fi
    fi
    id=$(head -n 1 "$file" | sed -n 's/.*"history_base":{[^}]*"thread_id":"\([0-9a-f-]\{36\}\)".*/\1/p')
    [ -n "$id" ] || break
  done
  grep -F "\"$session\"" "$home/session_index.jsonl" 2>/dev/null | tail -n 1 >"$1/title.json" || true
}

where_to_open() {
  local machine
  machine=$(answered machine)
  echo "Open it in the Codex app or at https://chatgpt.com/codex: choose the machine ${machine:-of workspace $workspace}, then the conversation \"$(answered_text name)\"."
}
