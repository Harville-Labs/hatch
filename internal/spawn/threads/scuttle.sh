export_thread() {
  [ -n "$start" ] || fail "$dir isn't a git repository, so hatch has no files to send. Go on without this command, and tell the owner that no files moved."
  session=$(printf '%s\n' "$dir" "$head" "$tree" | git hash-object --stdin)
}

where_to_open() {
  :
}
