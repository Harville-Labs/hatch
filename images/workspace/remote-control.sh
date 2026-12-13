#!/bin/sh
# Keeps one harness's Remote Control running in tmux session remote-control-<harness> once it is signed in, as
# `hatch-login --check` tells; when it can't tell, the supervisor goes ahead. The image ships every CLI, so the only
# wait is for a sign-in. Writes ~/.local/state/hatch/remote-control-<harness>.state for hatch-activity to report:
# waiting-login, starting, connected once the session shows the harness's ready line, or failed once the CLI is
# missing or its session ended before that line three times in a row. Claude's ready line carries the link to its
# environment, which goes to remote-control-<harness>.url, and codex's names this machine, which goes to .name.
set -u

harness=${1:-}
case $harness in
  claude)
    cli=claude
    # An API key or token outranks the browser login, and Remote Control refuses to start with one.
    run="env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u CLAUDE_CODE_OAUTH_TOKEN"
    args="remote-control --spawn=same-dir"
    ready="(Code anywhere|Continue coding) with the Claude mobile app or "
    ;;
  codex)
    cli=codex
    run=""
    args="remote-control --no-daemon"
    ready="This machine is available for remote control as "
    ;;
  t3)
    # `t3 up` signs in and then installs a systemd user service, which a workspace lacks; `t3 serve` is its foreground form.
    cli=t3
    run=""
    args="serve --no-lan"
    ready="tunnel connection registered"
    ;;
  opencode)
    # `opencode service start` detaches this same server; running it here keeps it supervised. Pairing is per device.
    # It is signed in once a provider is: `opencode auth list` lists one, or a *_API_KEY credential is set.
    cli=opencode
    run=""
    args="serve --service"
    ready="server listening"
    ;;
  *)
    echo "hatch-remote-control: unknown harness '$harness'; expected claude, codex, t3 or opencode" >&2
    exit 2
    ;;
esac

. /etc/profile.d/hatch.sh
session=remote-control-$harness
state=$HOME/.local/state/hatch
work=$HOME/work
mkdir -p "$work" "$state"

log() {
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*" >>"$state/$session.log"
}

write() {
  if [ -n "$2" ]; then
    printf '%s\n' "$2" >"$state/$session.$1.tmp" && mv -f "$state/$session.$1.tmp" "$state/$session.$1"
  else
    rm -f "$state/$session.$1"
  fi
}

# Turning Remote Control on in hatch answers the two questions claude asks on a terminal nobody watches: whether to
# enable Remote Control, and whether to trust the folder it runs in.
answer_claude() {
  config=$HOME/.claude.json
  [ -s "$config" ] || echo '{}' >"$config"
  jq -e --arg dir "$work" '.remoteDialogSeen == true and .projects[$dir].hasTrustDialogAccepted == true' "$config" >/dev/null 2>&1 && return
  if (umask 077 && jq --arg dir "$work" '.remoteDialogSeen = true | .projects[$dir].hasTrustDialogAccepted = true' "$config" >"$config.hatch.tmp"); then
    mv -f "$config.hatch.tmp" "$config"
    log "answered claude's first-run questions for $work"
  else
    rm -f "$config.hatch.tmp"
    log "could not update $config; claude may wait for an answer in tmux session $session"
  fi
}

found() {
  case $harness in
    claude) write url "$(echo "$1" | grep -Eo 'https://claude\.ai/code[A-Za-z0-9._~:/?#=&%-]*' | head -n 1)" ;;
    codex) write name "$(echo "$1" | sed -n "s/.*$ready\([A-Za-z0-9._-]\{1,64\}\)\..*/\1/p" | head -n 1)" ;;
  esac
}

waiting="" exits=0 seen=no
while :; do
  path=$(command -v "$cli" || true)
  if [ -z "$path" ]; then
    reason="$cli is not on PATH" status=failed
  elif hatch-login --check "$harness"; [ $? -eq 1 ]; then
    reason="$harness is not signed in" status=waiting-login
  else
    reason=""
  fi
  if [ -n "$reason" ]; then
    if tmux kill-session -t "=$session" 2>/dev/null; then log "stopped tmux session $session: $reason"; fi
    [ "$reason" = "$waiting" ] || log "waiting: $reason"
    waiting=$reason exits=0 seen=no
    write state "$status"
    write url ""
    write name ""
    sleep 30
    continue
  fi
  waiting=""
  if ! tmux has-session -t "=$session" 2>/dev/null; then
    if [ "$seen" = started ]; then
      exits=$((exits + 1))
      log "tmux session $session ended before $harness connected ($exits in a row)"
    fi
    [ "$harness" = claude ] && answer_claude
    if tmux new-session -d -s "$session" -x 250 -y 50 -c "$work" $run "$path" $args; then
      log "started $path $args in tmux session $session"
      seen=started
    else
      log "tmux could not start session $session"
    fi
  fi
  pane=$(tmux capture-pane -p -J -t "=$session:" 2>/dev/null || true)
  if echo "$pane" | grep -Eq "$ready"; then
    write state connected
    found "$pane"
    seen=connected exits=0
  elif [ "$exits" -ge 3 ]; then
    write state failed
  else
    write state starting
  fi
  sleep 10
done
