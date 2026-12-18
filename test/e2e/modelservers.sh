# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after models.sh and web.sh. ada adds model servers through the web API, as the Account page's
# Model servers card does: a probe pod, which the workspace NetworkPolicy holds, says plainly that a server not in
# isolation.modelEndpoints can't be reached, then lists its models once it is listed. The models ada picks reach every
# workspace's OpenCode, with the key only in her environment Secret, and a keyless server alone counts OpenCode as
# signed in for Remote Control.

# model_check prints the state of ada's latest model server check once it is no longer checking.
model_check() {
  for _ in $(seq 60); do
    state=$(bearer GET /api/model-servers | sed '$d' | jq -r '.check.state // "none"')
    [ "$state" != checking ] && break
    sleep 2
  done
  echo "$state"
}

# template_image points the chart's workspace template from image $1 to $2. The probe pod runs the template's image,
# which the chart pins to :latest, so kind would pull the last release, not this build. The API reads the template
# when it starts, so the template must be the chart's again before each helm upgrade, which would conflict with it.
template_image() {
  kubectl -n "$namespace" get configmap hatch-api -o json |
    jq --arg from "$1" --arg to "$2" '.data["workspace.yaml"] |= (split($from) | join($to))' |
    kubectl apply -f - >/dev/null 2>&1
}

restart_api() {
  kubectl -n "$namespace" rollout restart deploy/hatch-api >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  kill "$(cat "$work/hatch-api-forward.pid")" 2>/dev/null || true
  sleep 1
  forward_port "$namespace" hatch-api "$http_port:80"
}

# probe_said prints ada's model servers and what her latest probe pod logged and how it ended, for a failed check.
probe_said() {
  bearer GET /api/model-servers
  kubectl -n "$namespace" logs job/hatch-models-ada --tail=20 2>&1
  kubectl -n "$namespace" get pods -l job-name=hatch-models-ada -o jsonpath='{.items[*].status.containerStatuses[*].state}' 2>&1
}

prove_web_model_servers() {
  step "prove model servers from the Account page"
  template_image ghcr.io/harville-labs/hatch/workspace:latest "$workspace_image"
  restart_api
  kubectl create namespace e2e-model-servers >/dev/null
  kubectl -n e2e-model-servers create configmap openai-standin --from-file=test/e2e/openai-standin.py >/dev/null
  model_pod model-keyed | sed 's/namespace: e2e-models/namespace: e2e-model-servers/' | kubectl apply -f - >/dev/null
  kubectl -n e2e-model-servers wait --for=condition=Ready pod --all --timeout=120s >/dev/null
  keyed=http://model-keyed.e2e-model-servers.svc.cluster.local:8000/v1
  keyless=http://model-keyed.e2e-model-servers.svc.cluster.local:8001/v1

  out=$(bearer POST /api/model-servers "{\"name\":\"lab\",\"baseURL\":\"$keyed\",\"apiKey\":\"$env_value\"}")
  [ "$(printf "%s\n" "$out" | tail -1)" = 201 ] && ! printf "%s\n" "$out" | grep -qF "$env_value" &&
    pass "ada adds a model server with a key, which the answer never holds" || fail "POST /api/model-servers: $out"
  [ "$(model_check)" = unreachable ] && bearer GET /api/model-servers | grep -q 'isolation.modelEndpoints' &&
    pass "the check says a server not in isolation.modelEndpoints can't be reached, and names the setting" ||
    fail "the check of an unlisted server: $(probe_said)"
  kubectl -n "$namespace" logs job/hatch-models-ada 2>&1 | grep -q 'no NetworkPolicy holds it' &&
    fail "the probe found no NetworkPolicy holding it: $(probe_said)" ||
    pass "the probe waited until the NetworkPolicy held it, as the Kubernetes API stopped answering"

  template_image "$workspace_image" ghcr.io/harville-labs/hatch/workspace:latest
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 120s -f - >/dev/null <<VALUES
isolation:
  modelEndpoints:
    - namespace: e2e-model-servers
      podLabels: {app: model-keyed}
      ports: [8000, 8001]
VALUES
  sleep 5
  bearer POST /api/model-servers/lab/check >/dev/null
  [ "$(model_check)" = reachable ] && bearer GET /api/model-servers | sed '$d' | jq -e '.check.models == ["stand-in"]' >/dev/null &&
    pass "once listed, a check from a workspace lists the server's models with ada's key" ||
    fail "the check of a listed server: $(probe_said)"
  expect_ok "ada picks the model" sh -c "curl -fsS -X PUT -H 'Authorization: Bearer $web_token' -H 'Content-Type: application/json' \
    --data '{\"models\":[\"stand-in\"]}' $web_url/api/model-servers/lab/models | jq -e '.servers[0].models == [\"stand-in\"]'"
  config=$(kubectl -n "$namespace" get secret hatch-env-ada -o jsonpath='{.data.HATCH_OPENCODE_CONFIG}' | base64 -d)
  key=$(kubectl -n "$namespace" get secret hatch-env-ada -o jsonpath='{.data.HATCH_MODEL_LAB_KEY}' | base64 -d)
  echo "$config" | jq -e '.providers.lab.env == ["HATCH_MODEL_LAB_KEY"]' >/dev/null && [ "$key" = "$env_value" ] &&
    ! echo "$config" | grep -qF "$env_value" && pass "the OpenCode config names the key's variable, which holds the key" ||
    fail "hatch-env-ada: config $config"

  # shellcheck disable=SC2329 # eventually runs it by name
  opencode_lists() { client "$work/client" 'timeout 120 opencode models --standalone' 2>/dev/null | grep -qx "$1"; }
  eventually "a new session's OpenCode lists the model, as lab/stand-in" opencode_lists lab/stand-in
  expect_ok "OpenCode answers from the model server with the key from ada's environment" sh -c \
    "$(command -v ssh) $ssh_opts -p $port -i $work/client $workspace@127.0.0.1 'cd && timeout 120 opencode run --standalone -m lab/stand-in hi' 2>&1 |
     grep -q 'hello from the stand-in model server'"

  bearer DELETE /api/model-servers/lab >/dev/null
  # shellcheck disable=SC2329 # eventually runs it by name
  signed_out() { client "$work/client" 'hatch-login --check opencode; test $? = 1'; }
  eventually "with no model server and no provider, OpenCode isn't signed in" signed_out
  bearer POST /api/model-servers "{\"name\":\"keyless\",\"baseURL\":\"$keyless\"}" >/dev/null
  [ "$(model_check)" = reachable ] || fail "the check of a keyless server: $(probe_said)"
  bearer PUT /api/model-servers/keyless/models '{"models":["stand-in"]}' >/dev/null
  [ -z "$(kubectl -n "$namespace" get secret hatch-env-ada -o jsonpath='{.data.HATCH_MODEL_LAB_KEY}')" ] &&
    pass "removing a server deletes its key" || fail "HATCH_MODEL_LAB_KEY outlived its server"
  # shellcheck disable=SC2329 # eventually runs it by name
  keyless_signed_in() {
    client "$work/client" 'opencode models --standalone | grep -qx keyless/stand-in && hatch-login --check opencode'
  }
  eventually "a keyless model server alone counts OpenCode as signed in" keyless_signed_in

  bearer DELETE /api/model-servers/keyless >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --set-json 'isolation.modelEndpoints=[]' --wait --timeout 120s >/dev/null
  restart_api
  kubectl delete namespace e2e-model-servers --wait=false >/dev/null
}
