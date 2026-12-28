def moved:
  with_entries(select(.key | test("approv|permission|sandbox") | not))
  | .cwd = $dir
  | if has("runtime_workspace_roots") then .runtime_workspace_roots = [$dir] else . end;

fromjson?
| if .type == "session_meta" then .payload |= (moved | .source = "cli")
  elif .type == "turn_context" then .payload |= moved
  elif .type == "event_msg" and .payload.type == "thread_settings_applied" then .payload.thread_settings |= moved
  else . end
