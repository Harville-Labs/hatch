#!/bin/sh
# Keeps one harness's Remote Control running in tmux session remote-control-<harness>, once its CLI is installed and
# signed in, as `hatch-login --check` tells; when it can't tell, the supervisor goes ahead. The CLIs ask first-run
# questions or print pairing codes on a terminal, so the owner attaches to the session to answer or read them. Writes its state to
# ~/.local/state/hatch/remote-control-<harness>.state for hatch-activity to report: waiting-install, waiting-login,
# starting, or connected once the session shows the harness's connected marker. Codex has no marker yet.
set -u

harness=${1:-}
case $harness in
  claude)
    cli=claude
    # An API key or token outranks the browser login, and Remote Control refuses to start with one.
    run="env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u CLAUDE_CODE_OAUTH_TOKEN"
    args="remote-control --spawn=same-dir"
    connected="Connected"
    ;;
  codex)
    cli=codex
    run=""
    args="remote-control --no-daemon"
    connected=""
    ;;
  t3)
    # `t3 up` signs in and then installs a systemd user service, which a workspace lacks; `t3 serve` is its foreground form.
    cli=t3
    run=""
    args="serve --no-lan"
    connected="tunnel connection registered"
    ;;
  opencode)
    # `opencode service start` detaches this same server; running it here keeps it supervised. Pairing is per device.
    # It is signed in once a provider is: `opencode auth list` lists one, or a *_API_KEY credential is set.
    cli=opencode
    run=""
    args="serve --service"
    connected="server listening"
    ;;
  *)
    echo "hatch-remote-control: unknown harness '$harness'; expected claude, codex, t3 or opencode" >&2
    exit 2
    ;;
esac

. /etc/profile.d/hatch.sh
session=remote-control-$harness
state=$HOME/.local/state/hatch
mkdir -p "$HOME/work" "$state"

log() {
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*" >>"$state/$session.log"
}

report() {
  echo "$1" >"$state/$session.state.tmp" && mv -f "$state/$session.state.tmp" "$state/$session.state"
}

waiting=""
while :; do
  path=$(command -v "$cli" || true)
  if [ -z "$path" ]; then
    reason="$cli is not installed" status=waiting-install
  elif hatch-login --check "$harness"; [ $? -eq 1 ]; then
    reason="$harness is not signed in" status=waiting-login
  else
    reason=""
  fi
  if [ -n "$reason" ]; then
    if tmux kill-session -t "=$session" 2>/dev/null; then log "stopped tmux session $session: $reason"; fi
    [ "$reason" = "$waiting" ] || log "waiting: $reason"
    waiting=$reason
    report "$status"
    sleep 30
    continue
  fi
  waiting=""
  if ! tmux has-session -t "=$session" 2>/dev/null; then
    if tmux new-session -d -s "$session" -c "$HOME/work" $run "$path" $args; then
      log "started $path $args in tmux session $session"
    else
      log "tmux could not start session $session"
    fi
  fi
  if [ -n "$connected" ] && tmux capture-pane -p -t "=$session:" 2>/dev/null | grep -q "$connected"; then
    report connected
  else
    report starting
  fi
  sleep 10
done
