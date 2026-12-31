#!/bin/sh
set -u

harness=${1:-} moved=${2:-}
state=$HOME/.local/state/hatch
move=$state/moves/$moved
of_move() {
  cat "$move/$1" 2>/dev/null
}

case $harness in
claude)
  cli=claude
  installer=https://claude.ai/install.sh shell=bash
  prepare="unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN CLAUDE_CODE_OAUTH_TOKEN"
  set -- remote-control --spawn=same-dir
  ready="https://claude\.ai/code\?environment="
  ;;
codex)
  cli=codex
  installer=https://chatgpt.com/codex/install.sh shell=sh
  prepare=true
  set -- remote-control --no-daemon
  ready="This machine is available for remote control as "
  ;;
t3)
  cli=t3
  installer=https://t3.codes/install.sh shell=sh
  prepare=true
  set -- serve --no-lan
  ready="tunnel connection registered"
  ;;
opencode)
  cli=opencode
  installer=https://opencode.ai/v2/install shell=bash
  prepare=true
  set -- serve --service
  ready="server listening"
  ;;
antigravity)
  cli=agy
  installer=https://antigravity.google/cli/install.sh shell=bash
  prepare=true
  set -- --remote-control
  ready="Remote control on for this session\."
  ;;
scuttle)
  cli=scuttle
  installer=https://api.usescuttle.com/install.sh shell=sh
  prepare=true
  set -- service run
  ready="Scuttle is running at "
  ;;
*) cli="" prepare=true ;;
esac
link="" asks=""
if [ -n "$moved" ]; then
  set -- resume "$harness" "${moved#"$harness"-}"
  case $harness in
  claude) link=yes ready="https://claude\.ai/code/session_" ;;
  antigravity) link=yes ready="https://antigravity\.google\.com/r/" asks="enter (Confirm|Select)|Terms of Service" ;;
  pi) cli=pi installer=https://pi.dev/install.sh shell=sh ready="" ;;
  grok)
    cli=grok
    installer=https://x.ai/cli/unified/install.sh shell=bash
    ready="Shift\+Tab:mode" asks="Choose a sign-in method"
    ;;
  *) ready="" ;;
  esac
fi
if [ -z "$cli" ]; then
  echo "hatch-remote-control: unknown harness '$harness'; expected claude, codex, t3, opencode, antigravity or scuttle" >&2
  exit 2
fi

installer=${HATCH_INSTALLER_URL:-$installer}
backoff=${HATCH_INSTALL_BACKOFF:-20}
tries_max=5
retry=${HATCH_RETRY_BACKOFF:-10}
retry_max=$((retry * 30))

. /etc/profile.d/hatch.sh
session=remote-control-$harness
quiet="" log_max=262144
work=$HOME/work
if [ -n "$moved" ]; then
  session=moved-$moved
  work=$(of_move dir)
  exec 8>"$move/lock"
  flock -n 8 || exit 0
  [ -e "$move/ended" ] && exit 0
fi
mkdir -p "$work" "$state"

log() {
  [ -z "$quiet" ] || return 0
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*" >>"$state/$session.log"
  if [ "$(wc -c <"$state/$session.log")" -gt "$log_max" ]; then
    tail -c "$((log_max / 2))" "$state/$session.log" | tail -n +2 >"$state/$session.log.tmp" && mv -f "$state/$session.log.tmp" "$state/$session.log"
  fi
}

write() {
  if [ -n "$2" ]; then
    printf '%s\n' "$2" >"$state/$session.$1.tmp" && mv -f "$state/$session.$1.tmp" "$state/$session.$1"
  else
    rm -f "$state/$session.$1"
  fi
}

asked() {
  [ -z "$moved" ] && [ -e "$state/$session.reconnect" ]
}

pause() {
  left=$1
  while [ "$left" -gt 0 ] && ! asked; do
    sleep 1
    left=$((left - 1))
  done
}

stop_session() {
  pid=$(tmux display-message -p -t "=$session:" '#{pane_pid}' 2>/dev/null)
  tmux kill-session -t "=$session" 2>/dev/null || return 1
  checks=25
  while [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; do
    if [ "$checks" -eq 0 ]; then
      kill -KILL "$pid" 2>/dev/null
      return 0
    fi
    checks=$((checks - 1))
    sleep 0.2
  done
}

install_cli() {
  (
    flock 9
    command -v "$cli" >/dev/null || run_installer
  ) 9>"$state/install-$cli.lock"
  hash -r
  command -v "$cli" >/dev/null
}

run_installer() {
  script=$(mktemp "$state/$session.install.XXXXXX")
  log "installing $cli with $installer"
  curl -fsSL --retry 2 --connect-timeout 20 --max-time 300 -o "$script" "$installer" >>"$state/$session.log" 2>&1 &&
    timeout 900 "$shell" "$script" </dev/null >>"$state/$session.log" 2>&1 8>&- 9>&-
  rm -f "$script"
}

ensure_cli() {
  tries=0
  rm -f "$state/$session.retry"
  while ! command -v "$cli" >/dev/null; do
    if [ "$tries" -ge "$tries_max" ]; then
      write state install-failed
      if [ -e "$state/$session.retry" ] || asked; then
        rm -f "$state/$session.retry" "$state/$session.reconnect"
        log "retrying the install of $cli"
        tries=0
      else
        pause 3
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

answer_claude() {
  config=$HOME/.claude.json
  [ -s "$config" ] || echo '{}' >"$config"
  jq -e --arg dir "$work" '.remoteDialogSeen == true and .projects[$dir].hasTrustDialogAccepted == true' "$config" >/dev/null 2>&1 && return
  if (umask 077 && jq --arg dir "$work" '.remoteDialogSeen = true | .projects[$dir].hasTrustDialogAccepted = true' "$config" >"$config.hatch.$$"); then
    mv -f "$config.hatch.$$" "$config"
    log "answered claude's first-run questions for $work"
  else
    rm -f "$config.hatch.$$"
    log "could not update $config; claude may wait for an answer in tmux session $session"
  fi
}

answer_opencode() {
  timeout 30 "$path" service get 2>/dev/null </dev/null | jq -e 'has("remote")' >/dev/null 2>&1 && return
  if timeout 120 "$path" service set remote true </dev/null >>"$state/$session.log" 2>&1; then
    log "turned on opencode's relay for pairing"
  else
    log "could not turn on opencode's relay; pair over SSH with opencode pair --remote --yes"
  fi
}

model_servers() {
  cat /etc/hatch/env/HATCH_OPENCODE_CONFIG /etc/hatch/env/HATCH_MODEL_*_KEY 2>/dev/null | cksum
}

signed_out() {
  case $harness in
  grok) return 1 ;;
  pi)
    provider=$(of_move provider)
    [ -n "$provider" ] || return 1
    pi auth check --provider "$provider" >/dev/null 2>&1 </dev/null
    ;;
  *) hatch-login --check "$harness" ;;
  esac
  [ $? -eq 1 ]
}

codex_socket() {
  ls -t "${TMPDIR:-/tmp}"/codex-rc-*/rc.sock 2>/dev/null | head -n 1
}

found() {
  if [ -n "$moved" ]; then
    if [ -n "$link" ]; then write url "$opened"; fi
    return
  fi
  case $harness in
  claude)
    write url "$(echo "$1" | grep -Eo 'https://claude\.ai/code[A-Za-z0-9._~:/?#=&%-]*' | head -n 1)"
    write name "$(echo "$1" | awk '/claude\.ai\/code\?environment=/ { print prev; exit } NF { prev = $0 }' |
        sed -n 's/^ *\([a-z0-9][a-z0-9-]\{0,62\}\) *$/\1/p')"
    ;;
  codex) write name "$(echo "$1" | sed -n "s/.*$ready\([A-Za-z0-9._-]\{1,64\}\)\..*/\1/p" | head -n 1)" ;;
  scuttle) write name "$(jq -r '.environmentName // empty | select(test("^[A-Za-z0-9._-]{1,64}$"))' "$HOME/.scuttle/cloud.json" 2>/dev/null)" ;;
  esac
}

launch() {
  if [ -n "$moved" ]; then
    tmux new-session -d -s "$session" -x 250 -y 50 -c "$work" \
      sh -c ". /etc/profile.d/hatch.sh && $prepare && \"\$@\" && : >'$move/ended'" "$session" "$path" "$@" 8>&-
    return
  fi
  file=$state/$session.reason
  rm -f "$file.new"
  keep="tmux capture-pane -p -J -t '#{pane_id}' | timeout 10 '$(command -v hatch-login)' --reason -- '#{pane_dead_status}' '#{pane_dead_signal}'"
  tmux new-session -d -s "$session" -x 250 -y 50 -c "$work" \
    sh -c ". /etc/profile.d/hatch.sh && $prepare && exec \"\$@\"" "$session" "$path" "$@" \; \
    set-option -p remain-on-exit on \; set-option -p remain-on-exit-format '' \; \
    set-hook -p pane-died "run-shell \"{ $keep >'$file.tmp' && mv -f '$file.tmp' '$file.new'; } >/dev/null 2>&1 || true\" ; kill-pane"
}

login_print() {
  cat "$login_file" "$HOME/.local/share/opencode/auth.json" /etc/hatch/env/* 2>/dev/null | cksum
}

retry_soon() {
  exits=0 hold=0 quiet="" why=""
  write reason ""
}

wait_longer() {
  exits=$((exits + 1))
  hold=$retry_max
  if [ "$exits" -le 5 ]; then hold=$((retry << (exits - 1))); fi
  mv -f "$state/$session.reason.new" "$state/$session.reason" 2>/dev/null || write reason ""
  last=$why why=$(cat "$state/$session.reason" 2>/dev/null)
  quiet=""
  if [ "$exits" -gt 6 ] && [ "$why" = "$last" ] && [ $((exits % 12)) -ne 0 ]; then quiet=yes; fi
  log "tmux session $session ended before $harness connected ($exits in a row): ${why:-it left no reason}; the next try is in $hold seconds"
  login_was=$(login_print)
}

screen() {
  tmux capture-pane -p -J "$@" -t "=$session:" 2>/dev/null
}

link_in() {
  grep -Eo "$ready[A-Za-z0-9_?=%&-]+" | grep -vxF "$(of_move links)" | tail -n 1
}

lived() {
  [ $(($(date +%s) - $(tmux display-message -p -t "=$session:" '#{session_created}' 2>/dev/null || date +%s))) -ge "${HATCH_SETTLE:-10}" ]
}

settled() {
  if [ -n "$link" ]; then
    opened=$(echo "$pane" | link_in)
    [ -n "$opened" ] || opened=$(screen -S - | link_in)
    [ -n "$opened" ]
  elif [ -n "$ready" ]; then
    echo "$pane" | grep -Eq "$ready"
  else
    lived
  fi
}

polls=0 waiting="" exits=0 seen=no started_with="" hold=0 why="" login_was=""
login_file=$(hatch-login --login-file "$harness" 2>/dev/null)
write pids "$$"
if [ -n "$moved" ]; then
  write state starting
  write url ""
else
  rm -f "$state/$session.reconnect"
  write reason ""
fi
while :; do
  if asked; then
    if [ -z "$waiting" ]; then
      write state starting
      write url ""
      write name ""
    fi
    rm -f "$state/$session.reconnect"
    retry_soon
    if stop_session; then log "stopped tmux session $session to reconnect it"; fi
    seen=no
  fi
  ensure_cli
  path=$(command -v "$cli")
  [ -n "$moved" ] && path=$(command -v hatch-move)
  if signed_out; then
    reason="$harness is not signed in"
    [ -n "$moved" ] || retry_soon
    if tmux kill-session -t "=$session" 2>/dev/null; then log "stopped tmux session $session: $reason"; fi
    [ "$reason" = "$waiting" ] || log "waiting: $reason"
    waiting=$reason exits=0 seen=no
    write state waiting-login
    write url ""
    write name ""
    write pids "$$"
    pause 30
    continue
  fi
  waiting=""
  if [ "$harness" = opencode ] && [ -z "$moved" ] && [ "$(model_servers)" != "$started_with" ] && tmux kill-session -t "=$session" 2>/dev/null; then
    log "stopped tmux session $session to restart it: the model servers changed"
    seen=no
  fi
  if [ -n "$moved" ] && [ "$harness" = codex ]; then
    socket=$(codex_socket)
    if [ -z "$socket" ] || [ "$(cat "$state/remote-control-codex.state" 2>/dev/null)" != connected ]; then
      sleep 2
      continue
    fi
    if [ "$socket" != "$(of_move socket)" ]; then
      if tmux kill-session -t "=$session" 2>/dev/null; then log "stopped tmux session $session to restart it: codex's Remote Control started again"; fi
      echo "$socket" >"$move/socket"
    fi
  fi
  if ! tmux has-session -t "=$session" 2>/dev/null; then
    if { [ "$seen" = connected ] || [ "$seen" = running ]; } && [ -n "$moved" ] && [ -e "$move/ended" ]; then
      log "$harness was quit in tmux session $session"
      write state ended
      write url ""
      write pids ""
      exit 0
    fi
    [ -n "$moved" ] && rm -f "$move/ended"
    if [ "$seen" = started ] || [ "$seen" = running ]; then
      if [ -n "$moved" ]; then
        exits=$((exits + 1))
        log "tmux session $session ended before $harness connected ($exits in a row)"
      else
        wait_longer
        seen=no
      fi
    elif [ "$seen" = connected ] && [ -z "$moved" ]; then
      retry_soon
    fi
    if [ "$hold" -gt 0 ] && [ "$(login_print)" != "$login_was" ]; then
      retry_soon
      log "trying $harness again now: its sign-in or credentials changed"
    fi
    if [ "$hold" -gt 0 ]; then
      if [ "$exits" -ge 3 ]; then write state failed; else write state starting; fi
      write url ""
      write name ""
      write pids "$$"
      step=$((hold < 10 ? hold : 10))
      hold=$((hold - step))
      pause "$step"
      continue
    fi
    [ "$harness" = claude ] && answer_claude
    [ "$harness" = opencode ] && [ -z "$moved" ] && answer_opencode
    [ "$harness" = opencode ] && started_with=$(model_servers)
    if launch "$@"; then
      log "started $path $* in tmux session $session"
      seen=started
    else
      log "tmux could not start session $session"
      [ -n "$moved" ] || seen=started
    fi
  fi
  write pids "$$ $(tmux display-message -p -t "=$session:" '#{pane_pid}' 2>/dev/null || true)"
  pane=$(screen)
  if [ -n "$moved" ] && [ "$seen" = connected ]; then
    :
  elif settled; then
    found "$pane"
    write state connected
    if [ -n "$moved" ]; then
      rm -f "$move/prompt"
      exits=0
    elif [ "$exits" -gt 0 ]; then
      quiet=""
      log "$harness connected after $exits failed tries"
      retry_soon
    fi
    seen=connected
  elif [ "$seen" = connected ]; then
    write state connected
  elif [ "$exits" -ge 3 ]; then
    write state failed
  elif [ -n "$asks" ] && echo "$pane" | grep -Eq "$asks"; then
    write state waiting-owner
  else
    write state starting
    if [ -n "$moved" ] && lived && hatch-move delivered "$harness" "${moved#"$harness"-}"; then seen=running; fi
  fi
  polls=$((polls + 1))
  if [ -n "$moved" ] && [ "$seen" != connected ] && [ "$polls" -lt 180 ]; then sleep 1; else pause 10; fi
done
