#!/bin/sh
# shellcheck disable=SC2016 # single-quoted strings here are scripts and commands for the workspace's shell, which expands them
set -eu
cd "$(dirname "$0")/.."

tag=${HATCH_SMOKE_TAG:-smoke}
image=hatch/workspace:$tag
port=${HATCH_SMOKE_PORT:-2222}
activity_port=${HATCH_SMOKE_ACTIVITY_PORT:-8222}
login_port=${HATCH_SMOKE_LOGIN_PORT:-8224}
signin_port=${HATCH_SMOKE_SIGNIN_PORT:-8225}
install_port=${HATCH_SMOKE_INSTALL_PORT:-8226}
work=$(mktemp -d)
container=hatch-workspace-smoke-$$
login_container=hatch-login-smoke-$$
install_container=hatch-install-smoke-$$

# shellcheck disable=SC2329 # trap runs it
cleanup() {
  docker rm -f "$container" "$login_container" "$install_container" "$forge_container" "$tasks_container" "$model_container" >/dev/null 2>&1 || true
  docker run --rm -u 0 -v "$work:/w" --entrypoint rm "$image" -rf /w/sshd /w/home /w/fresh /w/upstream /w/env /w/login /w/forge /w/tasks /w/setup >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
. scripts/workspace-smoke-forges.sh
. scripts/workspace-smoke-tasks.sh
. scripts/workspace-smoke-setup.sh
. scripts/workspace-smoke-models.sh

REGISTRY=hatch TAGS=$tag docker buildx bake --load --progress=quiet workspace

mkdir -p "$work/sshd" "$work/home" "$work/fresh/.claude" "$work/installer" "$work/upstream" "$work/env"
printf '%s\n' 'sk-smoke $HOME "quoted" `x`' >"$work/env/SMOKE_TOKEN"
printf x >"$work/env/not-a-name"
printf sk-api >"$work/env/ANTHROPIC_API_KEY"
mkdir -p "$work/home/.local/bin" "$work/home/.claude" "$work/home/.codex"
ready_claude='·✔︎· Connected · work
    smoke-crispy-grove
Continue coding in the Claude mobile app or https://claude.ai/code?environment=env_smoke'
ready_codex='This machine is available for remote control as smoke-box. Pairing code: SMOKE-1234'
for harness in claude:12 codex:600; do
  seconds=${harness#*:} harness=${harness%:*}
  case $harness in (claude) ready=$ready_claude ;; (codex) ready=$ready_codex ;; esac
  # While ~/<harness>-drive exists the stand-in runs on the CPU, as a harness does while someone drives it.
  printf '#!/bin/sh\necho "$(pwd) ${ANTHROPIC_API_KEY-unset} $*" >>"$HOME/%s-runs"\necho "%s"
i=0; while [ $i -lt %s ]; do i=$((i + 1)); if [ -e "$HOME/%s-drive" ]; then timeout 1 sh -c "while :; do :; done"; else sleep 1; fi; done\n' \
    "$harness" "$ready" "$seconds" "$harness" >"$work/home/.local/bin/$harness"
  chmod +x "$work/home/.local/bin/$harness"
done
mkdir -p "$work/home/.opencode/bin"
# A stand-in OpenCode v2.5.1: `service set remote true` turns its relay on, and `serve --service` writes the service
# file and answers /api/info and /api/pair on loopback with Basic auth, as the real one does.
cat >"$work/home/.opencode/bin/opencode" <<'OPENCODE'
#!/usr/bin/env python3
import base64, http.server, json, os, sys
home = os.environ["HOME"]
args = " ".join(sys.argv[1:])
with open(f"{home}/opencode-runs", "a") as runs:
    print(args, file=runs)
remote = f"{home}/.opencode-remote"
if args == "service get":
    print(json.dumps({"password": "smoke-password", **({"remote": {}} if os.path.exists(remote) else {})}))
elif args == "service set remote true":
    print("Setting up remote access; this can take a minute...")
    open(remote, "w").close()
elif args == "serve --service":
    with open(f"{home}/opencode-serve-env", "w") as f:
        json.dump({k: os.environ.get(k) for k in ("OPENCODE_CONFIG", "HATCH_MODEL_LAB_KEY")}, f)
    pairs = 0
    class Service(http.server.BaseHTTPRequestHandler):
        def answer(self, body):
            if self.headers.get("Authorization") != "Basic " + base64.b64encode(b"opencode:smoke-password").decode():
                self.send_error(401)
                return
            data = json.dumps(body).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(data)
        def do_GET(self):
            if self.path == "/api/info":
                relay = ["https://smoke.opentunnel.example"] if os.path.exists(remote) else []
                self.answer({"urls": ["http://127.0.0.1:49374", *relay]})
        def do_POST(self):
            global pairs
            if self.path == "/api/pair":
                pairs += 1
                self.answer({"code": f"SmokePairingCode_{pairs}", "expires_in": 300})
        def log_message(self, *_):
            pass
    server = http.server.HTTPServer(("127.0.0.1", 49374), Service)
    os.makedirs(f"{home}/.local/state/opencode", exist_ok=True)
    with open(f"{home}/.local/state/opencode/service.json", "w") as f:
        json.dump({"url": "http://127.0.0.1:49374", "password": "smoke-password"}, f)
    print("server listening on http://127.0.0.1:49374", flush=True)
    server.serve_forever()
OPENCODE
chmod +x "$work/home/.opencode/bin/opencode"
printf '#!/bin/sh\necho "$(pwd) $*" >>"$HOME/t3-runs"\necho "Relay client tunnel connection registered"\nsleep 600\n' >"$work/home/.local/bin/t3"
chmod +x "$work/home/.local/bin/t3"
cat >"$work/home/.local/bin/agy" <<'AGY'
#!/bin/sh
if [ "$*" = "login --status" ]; then test -e "$HOME/.agy-signed-in"; exit; fi
echo "$(pwd) $*" >>"$HOME/agy-runs"
echo "Remote control on for this session."
sleep 15
printf '\033[2J\033[H> working on it\n'
sleep 600
AGY
chmod +x "$work/home/.local/bin/agy"
mkdir -p "$work/home/.t3/userdata/secrets"
echo credential >"$work/home/.t3/userdata/secrets/cloud-relay-environment-credential.bin"
echo '{}' >"$work/home/.claude/.credentials.json"
echo '{}' >"$work/fresh/.claude/.credentials.json"
: >"$work/home/.codex/auth.json"
cp charts/hatch/files/sshd_config "$work/sshd/sshd_config"
ssh-keygen -q -t ed25519 -N '' -C gateway-upstream -f "$work/upstream_key"
ssh-keygen -q -t ed25519 -N '' -C stranger -f "$work/stranger_key"
cp "$work/upstream_key.pub" "$work/upstream/authorized_keys"
docker run --rm -u 0 -v "$work:/w" --entrypoint sh "$image" -c \
  'chown -R 0:0 /w/sshd /w/upstream && chown -R 0:1000 /w/env && chmod 0440 /w/env/* && chown -R 1000:1000 /w/home /w/fresh'

host_key=/home/hatch/.local/state/hatch/ssh_host_ed25519_key
start() {
  docker run -d --name "$container" -p "127.0.0.1:$port:2222" -p "127.0.0.1:$activity_port:8222" -p "127.0.0.1:$signin_port:8224" \
    -v "$work/sshd:/etc/hatch/sshd:ro" \
    -v "$work/home:/home/hatch" \
    -v "$work/upstream:/etc/hatch/upstream:ro" \
    -v "$work/env:/etc/hatch/env:ro" \
    -e HATCH_REMOTE_CONTROL='claude codex t3 opencode antigravity bogus' -e HATCH_SIGNIN_TOKEN=smoke-signin \
    "$image" >/dev/null
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    if docker exec "$container" test -f "$host_key.pub" 2>/dev/null; then break; fi
    sleep 1
  done
}
start
printf '[127.0.0.1]:%s %s\n' "$port" "$(docker exec "$container" cat "$host_key.pub")" >"$work/known_hosts"

client() {
  ssh -F /dev/null -p "$port" -o BatchMode=yes -o ConnectTimeout=5 -o IdentitiesOnly=yes \
    -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$work/known_hosts" "$@"
}

await_sshd() {
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    if client -i "$work/upstream_key" hatch@127.0.0.1 true 2>/dev/null; then break; fi
    sleep 1
  done
}
await_sshd

failed=0
pass() { echo "ok   $1"; }
fail() { echo "FAIL $1" >&2; failed=1; }

expect_ok() {
  name=$1
  shift
  if out=$("$@" 2>&1); then pass "$name"; else fail "$name: $out"; fi
}

expect_publickey_refusal() {
  name=$1
  shift
  if out=$("$@" 2>&1); then
    fail "$name: login succeeded"
  elif echo "$out" | grep -q 'Permission denied (publickey)'; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

expect_ok "upstream key runs a command as hatch" client -i "$work/upstream_key" hatch@127.0.0.1 true
expect_ok "sftp lists the home directory" sh -c "echo ls -la | sftp -q -F /dev/null -P $port -o BatchMode=yes -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$work/known_hosts -i $work/upstream_key hatch@127.0.0.1"
expect_ok "TCP forwarding reaches a port inside the pod" sh -c "$(command -v ssh) -F /dev/null -p $port -o BatchMode=yes \
  -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$work/known_hosts -i $work/upstream_key \
  -W 127.0.0.1:2222 hatch@127.0.0.1 </dev/null | head -c 8 | grep -q '^SSH-2.0-'"
expect_ok "ssh sessions point the docker CLI at the workspace's daemon socket" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'test "$DOCKER_HOST" = unix:///run/docker/docker.sock && docker --version && docker buildx version && docker compose version'
expect_ok "the agent runtimes and tools are installed" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'node --version && npm --version && python3 --version && uv --version && tmux -V && rg --version && fd --version &&
   jq --version && make --version && cc --version && unzip -v && less --version && nano --version && xdg-open --version'
expect_ok "ssh sessions point X clients at the desktop and hatch-computer is installed" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'test "$DISPLAY" = :0 && hatch-computer -h 2>&1 | grep -q "computer tool" && command -v xdotool xterm xev xwininfo >/dev/null'
expect_ok "npm installs global packages into the home directory" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'test "$(npm config get prefix)" = /home/hatch/.local'
client -i "$work/upstream_key" hatch@127.0.0.1 \
  'mkdir -p ~/.local/bin ~/.opencode/bin && printf "#!/bin/sh\necho local\n" >~/.local/bin/smoke-local &&
   printf "#!/bin/sh\necho opencode\n" >~/.opencode/bin/smoke-opencode && chmod +x ~/.local/bin/smoke-local ~/.opencode/bin/smoke-opencode'
expect_ok "a non-interactive ssh command finds CLIs installed in the home directory" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'smoke-local && smoke-opencode'
expect_ok "a non-interactive login shell finds CLIs installed in the home directory" client -i "$work/upstream_key" hatch@127.0.0.1 \
  "bash -lc 'smoke-local && smoke-opencode && test \"\$LANG\" = C.UTF-8'"
expect_ok "an interactive login shell finds CLIs installed in the home directory" sh -c "echo 'smoke-local && smoke-opencode; exit' |
  $(command -v ssh) -F /dev/null -tt -p $port -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
  -o UserKnownHostsFile=$work/known_hosts -i $work/upstream_key hatch@127.0.0.1 | grep -q '^opencode'"
client -i "$work/upstream_key" hatch@127.0.0.1 'tmux new-session -d -s smoke sleep 600'
expect_ok "a tmux session survives the ssh session that started it" client -i "$work/upstream_key" hatch@127.0.0.1 'tmux has-session -t smoke'
expect_ok "a non-interactive ssh command gets the owner's environment verbatim" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'test "$SMOKE_TOKEN" = '"'"'sk-smoke $HOME "quoted" `x`'"'"
expect_ok "a login shell gets the owner's environment" client -i "$work/upstream_key" hatch@127.0.0.1 "bash -lc 'test -n \"\$SMOKE_TOKEN\"'"
expect_ok "a Secret key that isn't a variable name is skipped" client -i "$work/upstream_key" hatch@127.0.0.1 '! env | grep -q not-a-name'
expect_ok "ssh reads its config without a mounted MCP key" client -i "$work/upstream_key" hatch@127.0.0.1 'ssh -G hatch-mcp >/dev/null'
expect_ok "the activity report answers on 8222" sh -c "curl -fsS http://127.0.0.1:$activity_port/ | grep -q '\"idleSeconds\":'"
eventually() {
  name=$1
  seconds=$2
  shift 2
  for _ in $(seq "$seconds"); do
    if client -i "$work/upstream_key" hatch@127.0.0.1 "$@" >/dev/null 2>&1; then
      pass "$name"
      return
    fi
    sleep 1
  done
  fail "$name"
}
expect_ok "the image ships no agent CLI, so a fresh home directory has none on PATH" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'export HOME=$(mktemp -d /home/hatch/cli.XXXX) PATH=/usr/local/bin:/usr/bin:/bin && . /etc/profile.d/hatch.sh &&
   for cli in claude codex t3 opencode agy; do ! command -v $cli || exit 1; done && test ! -e /opt/hatch && rm -rf $HOME'
eventually "Remote Control runs a logged-in claude in tmux session remote-control-claude" 20 'tmux has-session -t =remote-control-claude'
expect_ok "claude runs remote-control in ~/work without the owner's API key" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'head -n 1 ~/claude-runs | grep -qx "/home/hatch/work unset remote-control --spawn=same-dir"'
eventually "the supervisor reports claude connected once its session prints its environment link" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-claude.state'
expect_ok "the supervisor keeps the environment link claude printed" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'grep -qx "https://claude.ai/code?environment=env_smoke" ~/.local/state/hatch/remote-control-claude.url &&
   grep -qx smoke-crispy-grove ~/.local/state/hatch/remote-control-claude.name'
expect_ok "the supervisor answers claude's first-run questions for ~/work" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'jq -e ".remoteDialogSeen == true and .projects[\"/home/hatch/work\"].hasTrustDialogAccepted == true" ~/.claude.json'
expect_ok "the activity report carries the Remote Control states" sh -c \
  "for _ in \$(seq 45); do curl -fsS http://127.0.0.1:$activity_port/ | jq -e '.remoteControl.claude == \"connected\" and .remoteControl.codex == \"waiting-login\" and .remoteControl.opencode == \"connected\" and (.remoteControl | has(\"bogus\") | not)' && exit; sleep 1; done; exit 1"
eventually "the supervisor starts claude again after it exits" 30 'test "$(wc -l <~/claude-runs)" -ge 2'
expect_ok "the supervisor logs each start" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'grep -q "started .*/claude remote-control" ~/.local/state/hatch/remote-control-claude.log'
expect_ok "the supervisor runs the CLIs the user installed as they are, and installs none" client -i "$work/upstream_key" hatch@127.0.0.1 \
  '! grep -q installing ~/.local/state/hatch/remote-control-claude.log ~/.local/state/hatch/remote-control-codex.log'
expect_ok "codex with an empty login file isn't started" client -i "$work/upstream_key" hatch@127.0.0.1 \
  '! tmux has-session -t =remote-control-codex 2>/dev/null && ! test -e ~/codex-runs &&
   grep -q "waiting: codex is not signed in" ~/.local/state/hatch/remote-control-codex.log &&
   grep -qx waiting-login ~/.local/state/hatch/remote-control-codex.state'
# shellcheck disable=SC2329 # expect_ok runs it by name
signins() {
  curl -fsS -H 'Authorization: Bearer smoke-signin' "http://127.0.0.1:$signin_port/" | jq -e "$1" >/dev/null
}
expect_ok "the sign-in server refuses a caller without its token" sh -c \
  "test \"\$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:$signin_port/)\" = 401"
expect_ok "the sign-in server reads each login from the workspace: an empty file, a login file, a provider key" signins \
  '[.harnesses[] | {(.harness): .signedIn}] | add == {"claude": "yes", "codex": "no", "t3": "yes", "opencode": "yes", "antigravity": "no"}'
expect_ok "an SSH session never gets the sign-in token" client -i "$work/upstream_key" hatch@127.0.0.1 '! env | grep -q HATCH_SIGNIN_TOKEN'
expect_ok "hatch-login --check exits 1 for a harness that isn't signed in" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'hatch-login --check codex; test $? -eq 1'
client -i "$work/upstream_key" hatch@127.0.0.1 'echo {} >~/.codex/auth.json'
expect_ok "a login made over SSH shows on the sign-in server" signins '.harnesses[] | select(.harness == "codex") | .signedIn == "yes"'
eventually "codex starts once it is logged in" 45 'grep -qx "/home/hatch/work sk-api remote-control --no-daemon" ~/codex-runs'
eventually "codex reports connected with the name it gives this machine" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-codex.state && grep -qx smoke-box ~/.local/state/hatch/remote-control-codex.name &&
   ! test -e ~/.local/state/hatch/remote-control-bogus.state'
expect_ok "the sign-in server reports the link and name, and never codex's pairing code" signins \
  '(.harnesses[] | select(.harness == "claude") | .remoteControlUrl == "https://claude.ai/code?environment=env_smoke" and .remoteControlName == "smoke-crispy-grove") and
   (.harnesses[] | select(.harness == "codex") | .remoteControlName == "smoke-box") and (tostring | contains("SMOKE-1234") | not)'
client -i "$work/upstream_key" hatch@127.0.0.1 ': >~/.codex/auth.json'
eventually "the supervisor stops codex once its login is removed" 45 \
  '! tmux has-session -t =remote-control-codex 2>/dev/null && grep -q "stopped tmux session remote-control-codex" ~/.local/state/hatch/remote-control-codex.log'
client -i "$work/upstream_key" hatch@127.0.0.1 'printf "#!/bin/sh\necho exiting >&2\n" >~/.local/bin/codex && echo {} >~/.codex/auth.json'
eventually "codex reports failed once its session ends before connecting three times in a row" 90 \
  'grep -qx failed ~/.local/state/hatch/remote-control-codex.state && grep -q "ended before codex connected (3 in a row)" ~/.local/state/hatch/remote-control-codex.log'
client -i "$work/upstream_key" hatch@127.0.0.1 ': >~/.codex/auth.json'
eventually "a signed-in t3 runs t3 serve --no-lan in tmux session remote-control-t3" 20 \
  'tmux has-session -t =remote-control-t3 && head -n 1 ~/t3-runs | grep -qx "/home/hatch/work serve --no-lan"'
eventually "the supervisor reports t3 connected once its relay tunnel registers" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-t3.state'
expect_ok "opencode runs opencode serve --service from ~/.opencode/bin" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'tmux has-session -t =remote-control-opencode && grep -qx "serve --service" ~/opencode-runs'
eventually "the supervisor reports opencode connected once its server listens" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-opencode.state'
expect_ok "the supervisor turns on opencode's relay once, before it starts the server" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'test "$(grep -n -x -e "service set remote true" -e "serve --service" ~/opencode-runs | cut -d: -f2 | head -n 2 | paste -sd,)" = "service set remote true,serve --service"'
# shellcheck disable=SC2329 # expect_ok runs it by name
pair() {
  curl -fsS -D "$work/pair-headers" -X POST -H 'Authorization: Bearer smoke-signin' "http://127.0.0.1:$signin_port/opencode/pair" >"$work/pairing" &&
    jq -e --arg n "$1" '.url == "https://smoke.opentunnel.example/auth/connect/SmokePairingCode_\($n)" and .expiresIn == 300' "$work/pairing" >/dev/null &&
    grep -qi '^cache-control: no-store' "$work/pair-headers"
}
expect_ok "the sign-in server refuses a pairing without its token" sh -c \
  "test \"\$(curl -s -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:$signin_port/opencode/pair)\" = 401"
expect_ok "the sign-in server asks opencode for a fresh one-time link on its relay, uncached" pair 1
expect_ok "a second pairing gets a new link" pair 2
expect_ok "a pairing link reaches no state file, log or sign-in status" sh -c \
  "! docker logs $container 2>&1 | grep -q SmokePairingCode && ! curl -fsS -H 'Authorization: Bearer smoke-signin' http://127.0.0.1:$signin_port/ | grep -q SmokePairingCode &&
   ! docker exec $container grep -rq SmokePairingCode /home/hatch/.local/state/hatch"
prove_model_servers
expect_ok "antigravity waits while agy login --status exits 1" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'grep -qx waiting-login ~/.local/state/hatch/remote-control-antigravity.state && ! test -e ~/agy-runs'
client -i "$work/upstream_key" hatch@127.0.0.1 ': >~/.agy-signed-in'
expect_ok "a sign-in over SSH shows on the sign-in server once agy login --status exits 0" signins \
  '.harnesses[] | select(.harness == "antigravity") | .signedIn == "yes"'
eventually "a signed-in agy runs agy --remote-control in ~/work in tmux session remote-control-antigravity" 45 \
  'tmux has-session -t =remote-control-antigravity && head -n 1 ~/agy-runs | grep -qx "/home/hatch/work --remote-control"'
eventually "the supervisor reports antigravity connected once agy says Remote Control is on" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-antigravity.state'
eventually "agy redraws its screen over the ready line" 20 '! tmux capture-pane -p -t =remote-control-antigravity: | grep -q "Remote control on"'
sleep 11
expect_ok "antigravity stays connected after the ready line is gone, and keeps no link or name" client -i "$work/upstream_key" hatch@127.0.0.1 \
  'grep -qx connected ~/.local/state/hatch/remote-control-antigravity.state &&
   ! test -e ~/.local/state/hatch/remote-control-antigravity.url && ! test -e ~/.local/state/hatch/remote-control-antigravity.name'
if docker logs "$container" 2>&1 | grep -q "unknown harness 'bogus'"; then pass "an unknown harness is logged and ignored"; else fail "an unknown harness is logged and ignored"; fi

client -i "$work/upstream_key" hatch@127.0.0.1 'tmux kill-session -t smoke'
# shellcheck disable=SC2329 # expect_ok runs it by name
report_shows() {
  for _ in $(seq 60); do
    if curl -fsS "http://127.0.0.1:$activity_port/" | jq -e "$1" >/dev/null; then return; fi
    sleep 1
  done
  curl -fsS "http://127.0.0.1:$activity_port/"
  return 1
}
expect_ok "a workspace running only connected Remote Control harnesses goes idle" \
  report_shows '.inUse == null and .idleSeconds >= 10 and .remoteControl.claude == "connected"'
client -i "$work/upstream_key" hatch@127.0.0.1 'touch ~/claude-drive'
expect_ok "a Remote Control harness running on the CPU keeps the workspace in use" \
  report_shows '.inUse == ["remote-control"] and .idleSeconds < 10'
client -i "$work/upstream_key" hatch@127.0.0.1 'rm ~/claude-drive && mkdir -p ~/.local/state/hatch/tasks/smoke && echo running >~/.local/state/hatch/tasks/smoke/state'
expect_ok "a running agent task keeps the workspace in use" report_shows '.inUse == ["task"]'
client -i "$work/upstream_key" hatch@127.0.0.1 'echo succeeded >~/.local/state/hatch/tasks/smoke/state'
expect_ok "a finished agent task doesn't" report_shows '.inUse == null and .idleSeconds >= 10'

expect_publickey_refusal "password login is refused" client -o PreferredAuthentications=password -o PubkeyAuthentication=no hatch@127.0.0.1 true
expect_publickey_refusal "keyboard-interactive login is refused" client -o PreferredAuthentications=keyboard-interactive -o PubkeyAuthentication=no hatch@127.0.0.1 true
expect_publickey_refusal "an unlisted key is refused" client -i "$work/stranger_key" hatch@127.0.0.1 true
expect_publickey_refusal "root is refused even with the listed key" client -i "$work/upstream_key" root@127.0.0.1 true

docker exec "$container" chmod 660 "$host_key"
docker rm -f "$container" >/dev/null
docker run --rm -u 0 -v "$work/home:/h" --entrypoint rm "$image" -f /h/.local/state/hatch/remote-control-claude.state
start
await_sshd
expect_ok "a restart keeps the host key made on first start, even after fsGroup loosens its mode" \
  client -i "$work/upstream_key" hatch@127.0.0.1 true
eventually "Remote Control connects again when a sleeping workspace wakes" 25 \
  'grep -qx connected ~/.local/state/hatch/remote-control-claude.state'

docker run -d --name "$install_container" -p "127.0.0.1:$install_port:8224" \
  -v "$work/sshd:/etc/hatch/sshd:ro" -v "$work/fresh:/home/hatch" -v "$work/upstream:/etc/hatch/upstream:ro" \
  -v "$work/installer:/opt/installer:ro" -e HATCH_INSTALLER_URL=file:///opt/installer/install.sh -e HATCH_INSTALL_BACKOFF=1 \
  -e HATCH_REMOTE_CONTROL=claude -e HATCH_SIGNIN_TOKEN=smoke-install "$image" >/dev/null
fresh_state() {
  docker exec "$install_container" cat /home/hatch/.local/state/hatch/remote-control-claude.state 2>/dev/null
}
await_state() {
  for _ in $(seq 60); do
    if [ "$(fresh_state)" = "$2" ]; then pass "$1"; return; fi
    sleep 1
  done
  fail "$1: the state is $(fresh_state)"
}
await_state "a missing CLI is installing while its download fails" installing
await_state "five failed downloads in a row end in install-failed" install-failed
expect_ok "each failed try is in the supervisor's log" docker exec "$install_container" \
  grep -q "could not install claude (try 5 of 5)" /home/hatch/.local/state/hatch/remote-control-claude.log
cat >"$work/installer/install.sh" <<'INSTALL'
#!/bin/sh
echo "stand-in installer ran"
mkdir -p "$HOME/.local/bin"
printf '#!/bin/sh\necho "Continue coding in the Claude mobile app or https://claude.ai/code?environment=env_install"\nsleep 600\n' >"$HOME/.local/bin/claude"
chmod +x "$HOME/.local/bin/claude"
INSTALL
expect_ok "Retry install on the sign-in server starts the install again" sh -c \
  "curl -fsS -X POST -H 'Authorization: Bearer smoke-install' http://127.0.0.1:$install_port/claude/install |
   jq -e '.remoteControl != \"install-failed\"'"
await_state "the retried install succeeds and claude connects" connected
expect_ok "the installer's output is in the supervisor's log, and claude runs from the home directory" docker exec "$install_container" sh -c \
  'grep -q "stand-in installer ran" ~/.local/state/hatch/remote-control-claude.log &&
   grep -q "installed claude at /home/hatch/.local/bin/claude" ~/.local/state/hatch/remote-control-claude.log'
docker rm -f "$install_container" >/dev/null

mkdir -p "$work/login/bin" "$work/login/claude"
cat >"$work/login/bin/claude" <<'CLI'
#!/bin/sh
echo "If the browser didn't open, visit:"
echo "https://claude.ai/oauth/authorize?code=true&state=smoke"
while read -r code; do
  case $code in
    good*) echo '{"claudeAiOauth":{}}' >"$HOME/.claude/.credentials.json"; exit 0 ;;
    *) echo "That doesn't look like the full code. Copy all of it, including the # in the middle." ;;
  esac
done
CLI
chmod +x "$work/login/bin/claude"
: >"$work/login/claude/.credentials.json"
docker run --rm -u 0 -v "$work:/w" --entrypoint chown "$image" -R 1000:1000 /w/login
docker run -d --name "$login_container" -p "127.0.0.1:$login_port:8224" -e HATCH_LOGIN_TOKEN=smoke-token \
  -e PATH=/opt/fake:/usr/local/bin:/usr/bin:/bin -v "$work/login/bin:/opt/fake:ro" \
  -v "$work/login/claude/.credentials.json:/home/hatch/.claude/.credentials.json" \
  --entrypoint /usr/bin/tini "$image" -- hatch-login --install false -- claude auth login >/dev/null
login_api() {
  curl -fsS -H 'Authorization: Bearer smoke-token' "$@"
}
for _ in $(seq 20); do
  if login_api "http://127.0.0.1:$login_port/" 2>/dev/null | jq -e '.url' >/dev/null; then break; fi
  sleep 1
done
expect_ok "hatch-login serves the CLI's authorize URL to the token's holder" sh -c \
  "curl -fsS -H 'Authorization: Bearer smoke-token' http://127.0.0.1:$login_port/ |
   jq -e '.state == \"pending\" and .url == \"https://claude.ai/oauth/authorize?code=true&state=smoke\"'"
expect_ok "hatch-login refuses a caller without the token" sh -c \
  "test \"\$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:$login_port/)\" = 401"
expect_ok "hatch-login passes on the CLI's answer to a malformed code" sh -c \
  "curl -fsS -H 'Authorization: Bearer smoke-token' -d '{\"code\":\"short\"}' http://127.0.0.1:$login_port/code |
   jq -e '.state == \"pending\" and (.message | startswith(\"That doesn\"))'"
expect_ok "hatch-login logs in with a good code, writing the bound file in place" sh -c \
  "curl -fsS -H 'Authorization: Bearer smoke-token' -d '{\"code\":\"good#smoke\"}' http://127.0.0.1:$login_port/code |
   jq -e '.state == \"loggedIn\"' && grep -q claudeAiOauth $work/login/claude/.credentials.json"
if docker logs "$login_container" 2>&1 | grep -q 'good#smoke'; then fail "hatch-login never logs the code"; else pass "hatch-login never logs the code"; fi
expect_ok "hatch-login --logout empties the login file" sh -c \
  "docker run --rm -v $work/login/claude/.credentials.json:/home/hatch/.claude/.credentials.json --entrypoint hatch-login \
   $image --logout /home/hatch/.claude/.credentials.json && test ! -s $work/login/claude/.credentials.json"
prove_forges
prove_tasks
prove_setup
prove_model_probe

if [ "$failed" != 0 ]; then docker logs "$container" >&2; fi
exit "$failed"
