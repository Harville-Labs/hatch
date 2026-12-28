rollout_of() {
  find "$1" -type f -name "rollout-*-$2.jsonl" | head -n 1
}

import_thread() {
  local home=$HOME/.codex rollout base before cut offset title
  local rollouts='^[0-9]{4}/[0-9]{2}/[0-9]{2}/rollout-[0-9T-]+-[0-9a-f-]{36}\.jsonl$'
  first_move
  thread=$session
  while IFS= read -r rollout; do
    [[ $rollout =~ $rollouts ]] || continue
    if [[ $rollout != *"$session.jsonl" ]] && [ -e "$home/sessions/$rollout" ]; then continue; fi
    unclaimed "$home/sessions/$rollout"
    mkdir -p "$home/sessions/${rollout%/*}"
    jq -cR --arg dir "$dir" -f "$threads/codex.jq" "$files/$rollout" | keep "$home/sessions/$rollout"
  done < <(cd "$files" && find . -type f | sed 's|^\./||' | sort)
  rollout=$(rollout_of "$files" "$session")
  [ -n "$rollout" ] || fail "the conversation that arrived has no rollout of its session"
  while IFS= read -r rollout; do
    base=$(head -n 1 "$rollout" | jq -r '.payload.history_base.thread_id // empty')
    [ -n "$base" ] || continue
    [[ $base =~ ^[0-9a-f-]{36}$ ]] || fail "the conversation it was forked from isn't valid"
    before=$(rollout_of "$home/sessions" "$base")
    [ -n "$before" ] || fail "the conversation it was forked from didn't arrive"
    cut=$(head -n 1 "$rollout" | jq '.payload.history_base.end_ordinal_exclusive')
    jq -e --argjson cut "$cut" 'select(.ordinal >= $cut - 1)' "$before" >/dev/null || fail "this workspace has an older copy of the conversation it was forked from"
    offset=$(jq -c --argjson cut "$cut" 'select(.ordinal < $cut)' "$before" | wc -c)
    { head -n 1 "$rollout" | jq -c --argjson offset "$offset" '.payload.history_base.end_byte_offset = $offset' && tail -n +2 "$rollout"; } | keep "$rollout.hatch"
    mv "$rollout.hatch" "$rollout"
  done < <(oldest_first)
  title=$(jq -r '.thread_name // empty' "$files/title.json" 2>/dev/null || true)
  name=${title:-$name}
  grep -qxF "[projects.\"$dir\"]" "$home/config.toml" 2>/dev/null ||
    printf '\n[projects."%s"]\ntrust_level = "trusted"\n' "$dir" >>"$home/config.toml"
}

oldest_first() {
  local id=$session rollout chain=()
  while [ -n "$id" ] && [ "${#chain[@]}" -lt 16 ]; do
    rollout=$(rollout_of "$HOME/.codex/sessions" "$id")
    [ -n "$rollout" ] || break
    chain=("$rollout" ${chain[@]+"${chain[@]}"})
    id=$(head -n 1 "$rollout" | jq -r '.payload.history_base.thread_id // empty' | grep -Ex '[0-9a-f-]{36}' || true)
  done
  printf '%s\n' ${chain[@]+"${chain[@]}"}
}

current_name() {
  grep -F "\"$session\"" "$HOME/.codex/session_index.jsonl" 2>/dev/null | tail -n 1 | jq -r '.thread_name // empty'
}

resume_thread() {
  exec codex resume "$thread" --remote "unix://$(cat "$move/socket")" -C "$dir" "$@"
}
