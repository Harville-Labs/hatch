#!/bin/sh
# Keeps one harness's Remote Control running in tmux session remote-control-<harness>, once its CLI is installed and
# logged in. The CLIs ask first-run questions on a terminal, so the owner attaches to the session once to answer them.
# Writes its state to ~/.local/state/hatch/remote-control-<harness>.state for hatch-activity to report: waiting-install,
# waiting-login, starting, or connected once the session shows the harness's connected marker. Codex has no marker yet.
set -u

harness=${1:-}
case $harness in
  claude)
    login=.claude/.credentials.json
    # An API key or token outranks the browser login, and Remote Control refuses to start with one.
    run="env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u CLAUDE_CODE_OAUTH_TOKEN"
    args="remote-control --spawn=same-dir"
    connected="Connected"
    ;;
  codex)
    login=.codex/auth.json
    run=""
    args="remote-control --no-daemon"
    connected=""
    ;;
  *)
    echo "hatch-remote-control: unknown harness '$harness'; expected claude or codex" >&2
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
  cli=$(command -v "$harness" || true)
  if [ -z "$cli" ]; then
    reason="$harness is not installed" status=waiting-install
  elif [ ! -s "$HOME/$login" ]; then
    reason="$harness is not logged in: ~/$login is missing or empty" status=waiting-login
  else
    reason=""
  fi
  if [ -n "$reason" ]; then
    [ "$reason" = "$waiting" ] || log "waiting: $reason"
    waiting=$reason
    report "$status"
    sleep 30
    continue
  fi
  waiting=""
  if ! tmux has-session -t "=$session" 2>/dev/null; then
    if tmux new-session -d -s "$session" -c "$HOME/work" $run "$cli" $args; then
      log "started $cli $args in tmux session $session"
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
