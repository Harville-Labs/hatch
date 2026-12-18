# shellcheck shell=sh disable=SC2016,SC2154 # workspace-smoke.sh sets the variables this file reads, then sources it; single-quoted strings are scripts for the container's shell
# Sourced by workspace-smoke.sh. Proves that hatch-login --models, which a model probe pod runs, reports a stand-in
# OpenAI-compatible server's models, a refused key, and each way a server can't be reached, within its 10 second bound.
# Then proves a workspace gives OpenCode the model servers from the Account page: every session points OPENCODE_CONFIG
# at hatch's file and exports each server's key, and the supervisor restarts OpenCode when they change.

model_container=hatch-models-smoke-$$

prove_model_probe() {
  docker run -d --name "$model_container" -v "$PWD/test/e2e/openai-standin.py:/opt/standin.py:ro" --entrypoint sh "$image" -c \
    'python3 /opt/standin.py 8000 stand-in sk-smoke-model & python3 /opt/standin.py 8001 keyless &
     python3 -c "import socket, time; s = socket.socket(); s.bind((\"127.0.0.1\", 8002)); s.listen(); time.sleep(600)" &
     sleep 600' >/dev/null
  for _ in $(seq 20); do docker exec "$model_container" curl -fsS http://127.0.0.1:8001/health >/dev/null 2>&1 && break; sleep 0.5; done
  # shellcheck disable=SC2329 # expect_ok runs it by name
  probe() {
    docker exec -e HATCH_MODEL_KEY="$2" "$model_container" sh -c \
      "hatch-login --models '$1' --result /tmp/probe >/dev/null 2>&1 && cat /tmp/probe" | jq -e "$3" >/dev/null
  }
  expect_ok "a probe lists the models of a server that takes its key" probe http://127.0.0.1:8000/v1 sk-smoke-model \
    '.state == "reachable" and .models == ["stand-in"]'
  expect_ok "a probe of a keyless server lists its models" probe http://127.0.0.1:8001/v1/ '' '.models == ["keyless"]'
  expect_ok "a probe says the server refused a wrong key" probe http://127.0.0.1:8000/v1 sk-wrong \
    '.state == "refused" and (.message | contains("refused the API key"))'
  expect_ok "a probe says a closed port refused the connection" probe http://127.0.0.1:9/v1 '' \
    '.state == "unreachable" and (.message | contains("refused the connection"))'
  expect_ok "a probe says a name doesn't resolve" probe http://model-server.invalid/v1 '' \
    '.state == "unreachable" and (.message | contains("resolve"))'
  started=$(date +%s)
  expect_ok "a probe of a server that never answers gives up and names isolation.modelEndpoints" probe http://127.0.0.1:8002/v1 '' \
    '.state == "unreachable" and (.message | contains("isolation.modelEndpoints"))'
  if [ $(($(date +%s) - started)) -le 15 ]; then pass "the probe gave up within 15 seconds"; else fail "the probe took $(($(date +%s) - started)) seconds"; fi
  expect_ok "the probe never logs the key" sh -c "! docker logs $model_container 2>&1 | grep -q sk-smoke-model"
  docker rm -f "$model_container" >/dev/null
}

prove_model_servers() {
  docker run --rm -u 0 -v "$work:/w" --entrypoint sh "$image" -c \
    'printf %s "{\"providers\":{\"lab\":{\"env\":[\"HATCH_MODEL_LAB_KEY\"]}}}" >/w/env/HATCH_OPENCODE_CONFIG &&
     printf sk-smoke-lab >/w/env/HATCH_MODEL_LAB_KEY && chown 0:1000 /w/env/HATCH_* && chmod 0440 /w/env/HATCH_*'
  expect_ok "ssh sessions point OpenCode at hatch's model servers and export their keys, not the config" \
    client -i "$work/upstream_key" hatch@127.0.0.1 \
    'test "$OPENCODE_CONFIG" = /etc/hatch/env/HATCH_OPENCODE_CONFIG && test "$HATCH_MODEL_LAB_KEY" = sk-smoke-lab &&
     ! env | grep -q "^HATCH_OPENCODE_CONFIG="'
  expect_ok "an OPENCODE_CONFIG the owner set elsewhere wins" client -i "$work/upstream_key" hatch@127.0.0.1 \
    'OPENCODE_CONFIG=/home/hatch/mine.json bash -lc "test \$OPENCODE_CONFIG = /home/hatch/mine.json"'
  eventually "the supervisor restarts opencode when the model servers change" 30 \
    'grep -q "the model servers changed" ~/.local/state/hatch/remote-control-opencode.log && test "$(grep -cx "serve --service" ~/opencode-runs)" -ge 2'
  eventually "the restarted opencode has the new config and key" 15 \
    'jq -e ".OPENCODE_CONFIG == \"/etc/hatch/env/HATCH_OPENCODE_CONFIG\" and .HATCH_MODEL_LAB_KEY == \"sk-smoke-lab\"" ~/opencode-serve-env'
  eventually "the restarted opencode connects again" 25 'grep -qx connected ~/.local/state/hatch/remote-control-opencode.state'
  docker run --rm -u 0 -v "$work:/w" --entrypoint rm "$image" -f /w/env/HATCH_OPENCODE_CONFIG /w/env/HATCH_MODEL_LAB_KEY
  expect_ok "ssh sessions drop OPENCODE_CONFIG once the last model server is gone" client -i "$work/upstream_key" hatch@127.0.0.1 \
    'test -z "${OPENCODE_CONFIG:-}" && test -z "${HATCH_MODEL_LAB_KEY:-}"'
}
