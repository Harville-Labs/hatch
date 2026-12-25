#!/bin/sh
set -u

[ -f /etc/hatch/mcp/ssh.conf ] || exit 0
. /etc/profile.d/hatch.sh
state=$HOME/.local/state/hatch
mkdir -p "$state"

once() {
  marker=$state/mcp-connected-$1
  [ -e "$marker" ] && return
  if "connect_$1" >>"$state/connect-mcp.log" 2>&1; then
    touch "$marker"
  else
    echo "hatch-connect-mcp: could not connect $1 to hatch; see $state/connect-mcp.log" >&2
  fi
}

connect_claude() {
  config=$HOME/.claude.json
  [ -s "$config" ] || (umask 077 && echo '{}' >"$config")
  (umask 077 && jq '.mcpServers.hatch //= {type: "stdio", command: "ssh", args: ["hatch-mcp"]}' "$config" >"$config.connect.tmp") &&
    mv -f "$config.connect.tmp" "$config"
}

connect_codex() {
  grep -qs '^\[mcp_servers\.hatch\]' "$HOME/.codex/config.toml" || timeout 60 codex mcp add hatch -- ssh hatch-mcp </dev/null
}

connect_opencode() {
  timeout 60 opencode mcp add hatch --global -- ssh hatch-mcp </dev/null
}

once claude
{
  once codex
  once opencode
} &
