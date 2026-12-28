import_thread() {
  local into title
  [ "$(jq -r .info.id "$files/summary.json" 2>/dev/null)" = "$session" ] || fail "the conversation that arrived isn't a Grok Build session"
  first_move
  thread=$session
  into=$HOME/.grok/sessions/$(jq -rn --arg dir "$dir" '$dir | @uri')/$session
  mkdir -p "${into%/*}"
  written+=("$into")
  (umask 077 && cp -R "$files" "$into")
  jq --arg dir "$dir" '.info.cwd = $dir | .git_root_dir = $dir' "$files/summary.json" | keep "$into/summary.json"
  title=$(jq -r '.generated_title // empty' "$files/summary.json")
  name=${title:-$name}
}

resume_thread() {
  exec grok --trust --resume "$thread" "$@"
}
