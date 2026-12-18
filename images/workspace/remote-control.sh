#!/bin/sh
# Keeps one harness's Remote Control running in tmux session remote-control-<harness> once it is signed in, as
# `hatch-login --check` tells; when it can't tell, the supervisor goes ahead. A CLI missing from PATH is installed with
# its vendor's installer into the home directory, where it stays and updates itself; one the user installed is used as
# it is. Writes ~/.local/state/hatch/remote-control-<harness>.state for hatch-activity to report: installing,
# install-failed once the install failed five times in a row, waiting-login, starting, connected from when the session
# shows the harness's ready line until it ends, or failed once its session ended before that line three times in a row.
# Claude's ready line carries the link to its environment, which goes to remote-control-<harness>.url, and codex's names
# this machine, which goes to .name. An install-failed harness tries again once remote-control-<harness>.retry appears.
# remote-control-<harness>.pids holds the supervisor's PID and, while its session runs, the harness command's, so
# hatch-activity counts the harness as in use only by the CPU it runs. OpenCode's pairing links are never read here: the
# sign-in server asks the running service for one when the owner pairs a device.
set -u

harness=${1:-}
case $harness in
  claude)
    cli=claude
    installer=https://claude.ai/install.sh shell=bash
    # An API key or token outranks the browser login, and Remote Control refuses to start with one.
    run="env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u CLAUDE_CODE_OAUTH_TOKEN"
    args="remote-control --spawn=same-dir"
    # Claude Code prints its environment's name, then a claude.ai/code?environment= link, once it is connected.
    ready="https://claude\.ai/code\?environment="
    ;;
  codex)
    cli=codex
    installer=https://chatgpt.com/codex/install.sh shell=sh
    run=""
    args="remote-control --no-daemon"
    ready="This machine is available for remote control as "
    ;;
  t3)
    # `t3 up` signs in and then installs a systemd user service, which a workspace lacks; `t3 serve` is its foreground form.
    cli=t3
    installer=https://t3.codes/install.sh shell=sh
    run=""
    args="serve --no-lan"
    ready="tunnel connection registered"
    ;;
  opencode)
    # `opencode service start` detaches this same server; running it here keeps it supervised. Pairing is per device,
    # through its relay, which answer_opencode turns on. It is signed in once a provider is: `opencode auth list` lists
    # one, a *_API_KEY credential is set, or its config sets one, as the model servers on the Account page do.
    cli=opencode
    installer=https://opencode.ai/v2/install shell=bash
    run=""
    args="serve --service"
    ready="server listening"
    ;;
  antigravity)
    # `agy remote-control start` registers a systemd user service, which a workspace lacks; `agy --remote-control` is
    # its foreground form: a CLI session reachable from antigravity.google.com until it exits.
    cli=agy
    installer=https://antigravity.google/cli/install.sh shell=bash
    run=""
    args="--remote-control"
    ready="Remote control on for this session\."
    ;;
  *)
    echo "hatch-remote-control: unknown harness '$harness'; expected claude, codex, t3, opencode or antigravity" >&2
    exit 2
    ;;
esac

# The image's smoke test sets these on the container to install from a stand-in quickly. They are read before the
# owner's credentials are exported, and hatch refuses a credential whose name starts with HATCH_.
installer=${HATCH_INSTALLER_URL:-$installer}
backoff=${HATCH_INSTALL_BACKOFF:-20}
tries_max=5

# shellcheck source=images/workspace/profile.sh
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

# Runs the vendor's installer as its docs do, with its output in the log, and succeeds once the CLI is on PATH.
install_cli() {
  script=$(mktemp "$state/$session.install.XXXXXX")
  log "installing $cli with $installer"
  curl -fsSL --retry 2 --connect-timeout 20 --max-time 300 -o "$script" "$installer" >>"$state/$session.log" 2>&1 &&
    timeout 900 "$shell" "$script" </dev/null >>"$state/$session.log" 2>&1
  rm -f "$script"
  hash -r
  command -v "$cli" >/dev/null
}

# Installs cli when it is missing: tries_max tries with exponential backoff, then install-failed until a retry.
ensure_cli() {
  tries=0
  rm -f "$state/$session.retry"
  while ! command -v "$cli" >/dev/null; do
    if [ "$tries" -ge "$tries_max" ]; then
      write state install-failed
      if [ -e "$state/$session.retry" ]; then
        rm -f "$state/$session.retry"
        log "retrying the install of $cli"
        tries=0
      else
        sleep 3
      fi
      continue
    fi
    tries=$((tries + 1))
    write state installing
    write url ""
    write name ""
    if install_cli; then
      log "installed $cli at $(command -v "$cli")"
      return
    fi
    log "could not install $cli (try $tries of $tries_max)"
    if [ "$tries" -lt "$tries_max" ]; then sleep $((backoff << (tries - 1))); fi
  done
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

# Turning Remote Control on in hatch is the answer to the question `opencode pair --remote` asks: whether to expose the
# server through its relay. Setting it while the server runs would stop it, so it is set before the server starts.
# `service get` prints the server's password, so its output goes only to jq.
answer_opencode() {
  timeout 30 "$path" service get 2>/dev/null </dev/null | jq -e 'has("remote")' >/dev/null 2>&1 && return
  if timeout 120 "$path" service set remote true </dev/null >>"$state/$session.log" 2>&1; then
    log "turned on opencode's relay for pairing"
  else
    log "could not turn on opencode's relay; pair over SSH with opencode pair --remote --yes"
  fi
}

# OpenCode reads its config and the model servers' keys only when it starts, so a change to them restarts it.
model_servers() {
  cat /etc/hatch/env/HATCH_OPENCODE_CONFIG /etc/hatch/env/HATCH_MODEL_*_KEY 2>/dev/null | cksum
}

found() {
  case $harness in
    claude)
      write url "$(echo "$1" | grep -Eo 'https://claude\.ai/code[A-Za-z0-9._~:/?#=&%-]*' | head -n 1)"
      write name "$(echo "$1" | awk '/claude\.ai\/code\?environment=/ { print prev; exit } NF { prev = $0 }' |
        sed -n 's/^ *\([a-z0-9][a-z0-9-]\{0,62\}\) *$/\1/p')"
      ;;
    codex) write name "$(echo "$1" | sed -n "s/.*$ready\([A-Za-z0-9._-]\{1,64\}\)\..*/\1/p" | head -n 1)" ;;
  esac
}

waiting="" exits=0 seen=no started_with=""
write pids "$$"
while :; do
  ensure_cli
  path=$(command -v "$cli")
  if hatch-login --check "$harness"; [ $? -eq 1 ]; then
    reason="$harness is not signed in"
    if tmux kill-session -t "=$session" 2>/dev/null; then log "stopped tmux session $session: $reason"; fi
    [ "$reason" = "$waiting" ] || log "waiting: $reason"
    waiting=$reason exits=0 seen=no
    write state waiting-login
    write url ""
    write name ""
    write pids "$$"
    sleep 30
    continue
  fi
  waiting=""
  if [ "$harness" = opencode ] && [ "$(model_servers)" != "$started_with" ] && tmux kill-session -t "=$session" 2>/dev/null; then
    log "stopped tmux session $session to restart it: the model servers changed"
    seen=no
  fi
  if ! tmux has-session -t "=$session" 2>/dev/null; then
    if [ "$seen" = started ]; then
      exits=$((exits + 1))
      log "tmux session $session ended before $harness connected ($exits in a row)"
    fi
    [ "$harness" = claude ] && answer_claude
    [ "$harness" = opencode ] && answer_opencode
    [ "$harness" = opencode ] && started_with=$(model_servers)
    # The tmux server keeps the environment it started with, so each start reads the owner's credentials again.
    # shellcheck disable=SC2086 # $run and $args are word lists from the harness table
    if tmux new-session -d -s "$session" -x 250 -y 50 -c "$work" \
      sh -c '. /etc/profile.d/hatch.sh && exec "$@"' "$session" $run "$path" $args; then
      log "started $path $args in tmux session $session"
      seen=started
    else
      log "tmux could not start session $session"
    fi
  fi
  write pids "$$ $(tmux display-message -p -t "=$session:" '#{pane_pid}' 2>/dev/null || true)"
  pane=$(tmux capture-pane -p -J -t "=$session:" 2>/dev/null || true)
  if echo "$pane" | grep -Eq "$ready"; then
    write state connected
    found "$pane"
    seen=connected exits=0
  elif [ "$seen" = connected ]; then
    write state connected
  elif [ "$exits" -ge 3 ]; then
    write state failed
  else
    write state starting
  fi
  sleep 10
done
