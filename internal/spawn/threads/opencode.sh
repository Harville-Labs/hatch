export_thread() {
  session=${OPENCODE_SESSION_ID:-}
  check_session "an OpenCode"
  command -v opencode >/dev/null || fail "opencode isn't on this shell's PATH, so its session can't be exported. Add it to PATH, $again."
  local id=$session n=99
  while [ -n "$id" ] && [ "$n" -gt 83 ]; do
    opencode session export "$id" >"$1/$n.json" 2>"$scratch/errors" </dev/null || fail "opencode couldn't export this session: $(why)"
    id=$(sed -n 's/^    "parentID": "\(ses_[A-Za-z0-9]*\)".*/\1/p' "$1/$n.json" | head -n 1)
    n=$((n - 1))
  done
  prompts=$(LC_ALL=C grep -cE '"(role|type)": "user"' "$1/99.json" || true)
}

where_to_open() {
  echo "Open it in OpenCode on a phone or browser paired with workspace $workspace: the session \"$(answered_text name)\". The workspace's page in hatch pairs a device."
}
