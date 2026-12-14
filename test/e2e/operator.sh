# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after web.sh, whose signed-in cookie jars it reuses. Makes other the chart's one operator and
# shows that other sees and acts on ada's workspaces through /api/admin while ada is refused, that no answer holds
# a key, and that the API logs each operator action with the operator's name.

prove_web_operator() {
  step "prove the operator view"
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set 'api.operators={other}' >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  kill "$(cat "$work/hatch-api-forward.pid")" 2>/dev/null || true
  sleep 1
  forward_port "$namespace" hatch-api "$http_port:80"

  expect_web "ada's session says she isn't an operator" 200 '"operator":false' ada GET /api/session
  expect_web "other's session says other is" 200 '"operator":true' other GET /api/session
  expect_web "ada can't list every workspace" 403 'api.operators' ada GET /api/admin/workspaces
  expect_web "ada can't list every User" 403 'api.operators' ada GET /api/admin/users
  expect_web "ada makes a workspace for other to act on" 201 '"name":"opsapp"' ada POST /api/workspaces \
    "{\"name\":\"opsapp\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\"}"
  expect_web "ada can't sleep it through the operator route" 403 'api.operators' ada POST /api/admin/workspaces/opsapp/sleep
  expect_web "other sees ada's workspace" 200 "\"name\":\"opsapp\",\"owner\":\"ada\"" other GET /api/admin/workspaces
  expect_web "other sees ada's use and quota" 200 '"name":"ada","quota"' other GET /api/admin/users
  out=$(web_call other GET /api/admin/users)$(web_call other GET /api/admin/workspaces)
  if printf "%s\n" "$out" | grep -qE 'ssh-ed25519|SHA256:|sshConfig|ada-sub'; then fail "an operator answer holds a key or identity: $out"; else
    pass "no operator answer holds a key, fingerprint, ssh config or OIDC subject"
  fi
  expect_web "other puts ada's workspace to sleep" 200 '"action":"sleep".*"owner":"ada"' other POST \
    /api/admin/workspaces/opsapp/sleep
  [ "$(sandbox_field opsapp '{.spec.operatingMode}')" = Suspended ] && pass "the operator's sleep suspends the Sandbox" ||
    fail "operatingMode after the operator's sleep: $(sandbox_field opsapp '{.spec.operatingMode}')"
  expect_web "other's delete without the name confirmed is refused" 400 'confirm' other DELETE /api/admin/workspaces/opsapp
  expect_web "other deletes ada's workspace" 200 '"action":"delete"' other DELETE '/api/admin/workspaces/opsapp?confirm=opsapp'
  kubectl -n "$namespace" wait --for=delete sandbox/opsapp --timeout=60s >/dev/null &&
    pass "the Sandbox the operator deleted is gone" || fail "sandbox/opsapp still exists"
  logs=$(kubectl -n "$namespace" logs deploy/hatch-api)
  for action in sleep delete; do
    printf "%s\n" "$logs" | grep '"msg":"operator action"' | grep '"operator":"other"' | grep "\"action\":\"$action\"" |
      grep -q '"owner":"ada","result":"done"' && pass "the API logs other's $action of ada's workspace" ||
      fail "no audit line for other's $action"
  done
  printf "%s\n" "$logs" | grep '"msg":"operator action"' | grep '"operator":"ada"' | grep -q '"result":"refused"' &&
    pass "the API logs ada's refused operator action" || fail "no audit line for ada's refused sleep"
}
