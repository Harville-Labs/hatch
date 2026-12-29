export_thread() {
  [ -n "$start" ] || fail "$dir can't move, because $no_files, so hatch has no files to send. Go on without this command, and tell the owner that no files moved."
  session=$(printf '%s\n' "$dir" "$mark" | git hash-object --stdin)
}

where_to_open() {
  :
}
