harness=$1 workspace=$2 host=$3 port=$4 host_key=$5 dir=$6 link_start=$7
start="" origin="" branch="" head="" left=""
again="then run this command again"

fail() {
  echo "$*"
  exit 1
}

left_behind() {
  git -c core.quotePath=false ls-files --others --ignored --exclude-standard --directory |
    grep -E '(^|/)(\.env[^/]*|\.dev\.vars|\.npmrc|[^/]*\.(pem|key|tfvars|local)|[^/]*(secret|credential)[^/]*)/?$' |
    LC_ALL=C tr -d '\000-\011\013-\037\177' | head -n 20 || true
}

pack_repository() {
  enter "$dir"
  need_whole_history
  pack_work "$workspace"
  git bundle create -q "$scratch/work" "refs/hatch/$workspace"
  git update-ref -d "refs/hatch/$workspace"
  branch=$(git symbolic-ref -q --short HEAD || true)
  left=$(left_behind)
}

connect_with() {
  local key
  echo "hatch-gateway $host_key" >"$scratch/known_hosts"
  options=(-p "$port" -T -C -o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=15 -o ControlPath=none -o ForwardAgent=no -o ClearAllForwardings=yes
    -o StrictHostKeyChecking=yes -o HostKeyAlias=hatch-gateway -o UpdateHostKeys=no
    -o "UserKnownHostsFile=$scratch/known_hosts" -o GlobalKnownHostsFile=/dev/null)
  while IFS= read -r key; do
    options+=(-o IdentitiesOnly=yes -i "$key")
  done < <(awk -v host="$host" '
    tolower($1) ~ /^(host|match)$/ { ours = 0 }
    tolower($1) == "hostname" { ours = $2 == host }
    ours && tolower($1) == "identityfile" && !seen[$2]++ { print $2 }' ~/.ssh/config 2>/dev/null | head -n 5)
}

there() {
  ssh "${options[@]}" "$workspace@$host" hatch-move "$@" 2>"$scratch/errors"
}

why() {
  LC_ALL=C tr -d '\000-\011\013-\037\177' <"$scratch/errors" | grep -v '^Warning: ' | tail -n 3 | cut -c1-400
}

explain() {
  case $1 in
  255) fail "The connection to workspace $workspace broke: $(why). Check this computer's network, $again." ;;
  127) fail "Workspace $workspace runs an image that can't take a conversation. Call sleep_workspace, then wake_workspace, to move it to hatch's latest image, $again." ;;
  *) fail "Workspace $workspace refused the conversation: $(why)" ;;
  esac
}

await_workspace() {
  local deadline=$((SECONDS + 300)) refused=0 began status
  echo "Waiting for workspace $workspace."
  while :; do
    began=$SECONDS status=0
    there find "$harness" "$session" >"$scratch/answer" || status=$?
    [ "$status" -ne 0 ] || return 0
    [ "$status" -eq 255 ] || explain "$status"
    if grep -q 'Host key verification failed' "$scratch/errors"; then
      fail "$host didn't prove that it is your hatch gateway: its host key isn't the one hatch gave. Nothing was sent. Tell the owner."
    fi
    if grep -q 'Permission denied' "$scratch/errors" && [ $((SECONDS - began)) -lt 30 ]; then
      refused=$((refused + 1))
      [ "$refused" -lt 3 ] || fail "hatch didn't accept an SSH key from this computer. Nothing was sent. Call connect_computer with this computer's key, write the sshConfig it answers into ~/.ssh/config, $again."
    fi
    [ "$SECONDS" -lt "$deadline" ] || fail "Workspace $workspace didn't answer within 5 minutes: $(why). Nothing was sent. get_workspace shows its state. Once it runs, run this command again."
    sleep 3
  done
}

header() {
  printf '%s\n' "harness $harness" "session $session" "workspace $workspace" \
    "computer $(hostname | cut -d. -f1 | LC_ALL=C tr -c 'A-Za-z0-9\n' - | cut -c1-64)" \
    "project $(basename "${top:-$dir}" | tr -d '\n')" "branch $branch" "head $head" "start $start" "origin $origin" \
    "thread $(($(wc -c <"$scratch/thread")))" "work $(($(wc -c <"$scratch/work")))" ""
}

send() {
  local status=0
  echo "Sending the conversation and $(if [ -n "$start" ]; then echo "the repository"; else echo "no files: $dir isn't a git repository"; fi)."
  { header && cat "$scratch/thread" "$scratch/work"; } | there receive >"$scratch/answer" || status=${PIPESTATUS[1]}
  [ "$status" -eq 0 ] || explain "$status"
}

answered() {
  sed -n "s/^$1 //p" "$scratch/answer" | head -n 1 | LC_ALL=C tr -cd 'A-Za-z0-9._~:/?#=&%-'
}

report() {
  local link
  link=$(answered link)
  echo "Moved: this conversation is now in workspace $workspace, in $(answered dir)."
  if [ -n "$left" ]; then
    echo "Not moved, because git ignores them: $(echo "$left" | paste -sd, - | sed 's/,/, /g')"
  fi
  case $(answered state) in
  connected)
    case $link in
    "$link_start"?*) echo "Open it here: $link" ;;
    *) fail "It runs there, but it gave no link." ;;
    esac
    ;;
  waiting-login) echo "$harness isn't signed in there yet. Once the owner signs in, the conversation continues there by itself. Run this command again then to get its link." ;;
  failed | install-failed) echo "$harness keeps stopping there. Its log is ~/.local/state/hatch/moved-$harness-$session.log in the workspace." ;;
  *) echo "$harness is still starting there. Run this command again in a minute to get its link." ;;
  esac
}

command -v ssh >/dev/null || fail "ssh isn't installed on this computer"
cd -- "$dir" 2>/dev/null || fail "$dir isn't a directory on this computer; call move_session again with the directory this session works in"
export_thread "$scratch/thread"
: >"$scratch/work"
if git rev-parse --show-toplevel >/dev/null 2>&1; then pack_repository; fi
connect_with
await_workspace
if [ "$(answered state)" = new ]; then send; fi
report
