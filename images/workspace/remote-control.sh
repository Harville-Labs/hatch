#!/bin/sh
# Keeps one harness's Remote Control running in tmux session remote-control-<harness>, once its CLI is installed and,
# for a harness with a known login file, logged in. The CLIs ask first-run questions or print pairing codes on a
# terminal, so the owner attaches to the session to answer or read them. Writes its state to
# ~/.local/state/hatch/remote-control-<harness>.state for hatch-activity to report: waiting-install, waiting-login,
# starting, or connected once the session shows the harness's connected marker. Codex has no marker yet.
set -u

harness=${1:-}
case $harness in
  claude)
    cli=claude
    login=.claude/.credentials.json
    # An API key or token outranks the browser login, and Remote Control refuses to start with one.
    run="env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u CLAUDE_CODE_OAUTH_TOKEN"
    args="remote-control --spawn=same-dir"
    connected="Connected"
    ;;
  codex)
    cli=codex
    login=.codex/auth.json
    run=""
    args="remote-control --no-daemon"
    connected=""
    ;;
  t3)
    # `t3 up` signs in and then installs a systemd user service, which a workspace lacks; `t3 serve` is its foreground form.
    cli=t3
    login=.t3/userdata/secrets/cloud-relay-environment-credential.bin
    run=""
    args="serve --no-lan"
    connected="tunnel connection registered"
    ;;
  antigravity)
    # `agy remote-control start` registers a systemd user service, which a workspace lacks; this is the foreground form.
    cli=agy
    login=""
    run=""
    args="--remote-control"
    connected="Remote control on for this session"
    ;;
  *)
    echo "hatch-remote-control: unknown harness '$harness'; expected claude, codex, t3 or antigravity" >&2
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
  elif [ -n "$login" ] && [ ! -s "$HOME/$login" ]; then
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
