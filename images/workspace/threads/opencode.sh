import_thread() {
  local saved title
  [[ $session =~ ^ses_[A-Za-z0-9]+$ ]] || fail "an OpenCode session id starts with ses_"
  first_move
  thread=$session
  mkdir "$partial/sessions"
  for saved in "$files"/*.json; do
    jq -e '.info.id | test("^ses_[A-Za-z0-9]+$")' "$saved" >/dev/null 2>&1 || fail "the conversation that arrived isn't an OpenCode export"
    jq -c '{title: (.info.title // ""), id: .info.id}' "$saved" >"$partial/last"
    keep "$partial/sessions/${saved##*/}" <"$saved"
  done
  [ "$(jq -r .id "$partial/last" 2>/dev/null)" = "$session" ] || fail "the conversation that arrived isn't the session's own"
  title=$(jq -r .title "$partial/last")
  name=${title:-$name}
  rm "$partial/last"
}

resume_thread() {
  local saved
  for _ in $(seq 60); do
    if opencode service status 2>/dev/null | grep -q '^http'; then break; fi
    sleep 1
  done
  for saved in "$move"/sessions/*.json; do
    [ -e "$saved" ] || continue
    opencode session import "$saved" --directory "$dir" || exit 1
    rm "$saved"
  done
  exec opencode -s "$thread" ${1:+--prompt "$1"}
}
