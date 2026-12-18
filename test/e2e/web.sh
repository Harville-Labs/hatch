# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after http.sh, whose test issuer and HTTP endpoint it reuses. Turns on the web app and drives it
# with curl and a cookie jar per person: ada signs in through the issuer's /authorize, lists, creates, sleeps, wakes
# and deletes a workspace; other can't see or delete it; an unmapped subject is sent back with signin=unmapped; a
# cross-origin write is refused; and prove_web_desktop streams ada's desktop to her browser only.
# prove_web_self_service then has ada add an SSH key in the browser and log in with it, set a credential with a
# bearer token from a script and read it in a session, and shows admission and RBAC keep the API's ServiceAccount
# to sshKeys and hatch-env-* Secrets, unable to read any Secret.

web_url=http://127.0.0.1:$http_port

# web_signin signs in as subject with a fresh cookie jar named for who, and prints where the app sent the browser.
web_signin() {
  jar=$work/web-$1.jar
  rm -f "$jar"
  authorize=$(curl -s -o /dev/null -w '%{redirect_url}' -c "$jar" -b "$jar" "$web_url/auth/login")
  callback=$(curl -s -o /dev/null -w '%{redirect_url}' "$authorize&subject=$2")
  curl -s -o /dev/null -w '%{redirect_url}' -c "$jar" -b "$jar" "$callback"
}

# web_call who method path [body] prints the answer's body, then its status on a line of its own.
web_call() {
  jar=$work/web-$1.jar
  touch "$jar"
  if [ -n "${4:-}" ]; then
    curl -s -b "$jar" -c "$jar" -X "$2" -H 'Content-Type: application/json' --data "$4" -w '\n%{http_code}' "$web_url$3"
  else
    curl -s -b "$jar" -c "$jar" -X "$2" -w '\n%{http_code}' "$web_url$3"
  fi
}

# web_stream who workspace origin opens a desktop stream's WebSocket for 3 seconds, keeps what came through in
# $work/web-stream, and prints the handshake's status.
web_stream() {
  curl -s --http1.1 -b "$work/web-$1.jar" --max-time 3 -o "$work/web-stream" -w '%{http_code}' \
    -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' \
    -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' -H "Origin: $3" "$web_url/api/workspaces/$2/desktop" || true
}

# web_asleep_since workspace succeeds once ada's asleep workspace reports when it fell asleep.
web_asleep_since() {
  web_call ada GET "/api/workspaces/$1" | grep -q '"state":"suspended".*"since":"20'
}

expect_web() {
  name=$1
  status=$2
  pattern=$3
  shift 3
  out=$(web_call "$@")
  if [ "$(printf "%s\n" "$out" | tail -1)" = "$status" ] && printf "%s\n" "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

prove_web() {
  step "prove the web app"
  kubectl -n "$namespace" create secret generic hatch-web --from-literal=client-secret="$oidc_client_secret" \
    --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set api.web.enabled=true --set api.web.clientSecret.name=hatch-web >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  kill "$(cat "$work/hatch-api-forward.pid")" 2>/dev/null || true
  sleep 1
  forward_port "$namespace" hatch-api "$http_port:80"

  page=$(curl -s -D - "$web_url/workspaces" | tr -d '\r')
  echo "$page" | head -1 | grep -q ' 200' && echo "$page" | grep -qi '^content-type: text/html' &&
    echo "$page" | grep -qi "^content-security-policy: frame-ancestors 'none'" &&
    pass "the API serves the app's index.html for an app route, with its security headers" || fail "GET /workspaces: $page"

  expect_web "no session gets 401" 401 '"error"' nobody GET /api/workspaces
  to=$(web_signin ada ada-sub)
  [ "$to" = "$web_url/" ] && pass "ada signs in through the issuer and lands on the app" || fail "ada's sign-in ended at '$to'"
  expect_web "the session is ada's, with her quota and the sizes" 200 '"user":"ada".*"defaultSize"' ada GET /api/session
  expect_web "ada's list shows her workspace" 200 "\"name\":\"$workspace\"" ada GET /api/workspaces
  expect_web "ada's running workspace says since when it runs" 200 '"state":"running".*"since":"20' ada GET \
    "/api/workspaces/$workspace"
  expect_web "ada reads her running workspace's sshd log" 200 '"container":"workspace".*"log":".*Server listening' ada GET \
    "/api/workspaces/$workspace/logs?lines=5000"
  expect_web "a login Job's container is no log source" 400 'no such container' ada GET \
    "/api/workspaces/$workspace/logs?container=hatch-login"
  expect_web "ada creates a workspace from the browser" 201 '"name":"webapp"' ada POST /api/workspaces \
    "{\"name\":\"webapp\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\"}"
  [ "$(sandbox_field webapp '{.metadata.labels.hatch\.harville\.dev/owner}')" = ada ] &&
    pass "the workspace made in the browser belongs to ada" || fail "owner label: $(sandbox_field webapp '{.metadata.labels}')"
  expect_web "ada gets it with its ssh config" 200 '"sshConfig":"Host webapp' ada GET /api/workspaces/webapp
  expect_web "ada puts it to sleep" 200 '"state":"suspended"' ada POST /api/workspaces/webapp/sleep
  [ "$(sandbox_field webapp '{.spec.operatingMode}')" = Suspended ] && pass "sleep suspends the Sandbox" ||
    fail "operatingMode after sleep: $(sandbox_field webapp '{.spec.operatingMode}')"
  eventually "the asleep workspace says since when it slept" web_asleep_since webapp
  expect_web "ada wakes it" 200 '"name":"webapp"' ada POST /api/workspaces/webapp/wake
  [ "$(sandbox_field webapp '{.spec.operatingMode}')" = Running ] && pass "wake resumes the Sandbox" ||
    fail "operatingMode after wake: $(sandbox_field webapp '{.spec.operatingMode}')"
  out=$(curl -s -b "$work/web-ada.jar" -X POST -H 'Origin: https://evil.example.com' -w '\n%{http_code}' \
    "$web_url/api/workspaces/webapp/sleep")
  [ "$(printf "%s\n" "$out" | tail -1)" = 403 ] && [ "$(sandbox_field webapp '{.spec.operatingMode}')" = Running ] &&
    pass "a cross-origin sleep is refused and changes nothing" || fail "cross-origin sleep: $out"
  expect_web "ada gives it two Remote Control harnesses, as an agent can" 200 '"remoteControl":\["claude","codex"\]' \
    ada PATCH /api/workspaces/webapp '{"remoteControl":["claude","codex"]}'
  expect_web "picking one harness in the app replaces both" 200 '"remoteControl":\["codex"\]' \
    ada PATCH /api/workspaces/webapp '{"remoteControl":["codex"]}'

  to=$(web_signin other other-sub)
  [ "$to" = "$web_url/" ] && pass "other signs in" || fail "other's sign-in ended at '$to'"
  out=$(web_call other GET /api/workspaces)
  if printf "%s\n" "$out" | grep -q '"name":"webapp"'; then fail "other lists ada's workspace: $out"; else
    pass "other doesn't list ada's workspace"
  fi
  expect_web "other can't get ada's workspace" 404 'no workspace with that name' other GET /api/workspaces/webapp
  expect_web "other can't read ada's logs" 404 'no workspace with that name' other GET "/api/workspaces/$workspace/logs"
  expect_web "other can't delete ada's workspace" 404 'no workspace with that name' other DELETE \
    '/api/workspaces/webapp?confirm=webapp'
  sandbox_field webapp '{.metadata.name}' | grep -qx webapp && pass "ada's workspace survives other's delete" ||
    fail "webapp is gone after other's delete"

  to=$(web_signin eve eve-sub)
  [ "$to" = "$web_url/?signin=unmapped" ] && pass "an unmapped subject is sent back with signin=unmapped" ||
    fail "eve's sign-in ended at '$to'"
  expect_web "an unmapped subject gets no session" 401 '"error"' eve GET /api/session

  expect_web "ada deletes the workspace" 200 '"deleted":"webapp"' ada DELETE '/api/workspaces/webapp?confirm=webapp'
  kubectl -n "$namespace" wait --for=delete sandbox/webapp --timeout=60s >/dev/null &&
    pass "the Sandbox deleted in the browser is gone" || fail "sandbox/webapp still exists"
  prove_web_desktop
  prove_web_self_service
  prove_web_tasks
  prove_web_model_servers
  prove_web_operator
  expect_web "signing out ends the session" 204 '' ada POST /auth/logout
  expect_web "the signed-out jar gets 401" 401 '"error"' ada GET /api/session
}

# eventually name command... passes once command succeeds within a minute.
eventually() {
  name=$1
  shift
  for _ in $(seq 60); do
    "$@" >/dev/null 2>&1 && break
    sleep 3
  done
  expect_ok "$name" "$@"
}

refused_login() { ! client "$1" true; }
session_env() { [ "$(client "$work/client" "printenv $1 || echo unset" 2>/dev/null)" = "$2" ]; }

# bearer method path [body] calls the API as a script does, with ada's token and no cookie, and prints the body,
# then the status on a line of its own.
bearer() {
  if [ -n "${3:-}" ]; then
    curl -s -X "$1" -H "Authorization: Bearer $web_token" -H 'Content-Type: application/json' --data "$3" \
      -w '\n%{http_code}' "$web_url$2"
  else
    curl -s -X "$1" -H "Authorization: Bearer $web_token" -w '\n%{http_code}' "$web_url$2"
  fi
}

# expect_api_refused name pattern command... passes when command, run as the API's ServiceAccount, fails with
# pattern in its output and none of the gateway keys' values.
expect_api_refused() {
  name=$1
  pattern=$2
  shift 2
  if out=$(kubectl -n "$namespace" --as="system:serviceaccount:$namespace:hatch-api" "$@" 2>&1); then
    fail "$name: it was allowed"
    return
  fi
  leaked=$(kubectl -n "$namespace" get secret hatch-gateway-keys -o json | jq -r '.data[]' | while read -r value; do
    if printf "%s\n" "$out" | grep -qF "$value"; then echo leaked; fi
  done)
  if [ -n "$leaked" ]; then
    fail "$name: the answer holds key data"
  elif printf "%s\n" "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

prove_web_self_service() {
  step "prove self-service keys and credentials"
  ssh-keygen -q -t ed25519 -N '' -C web-added -f "$work/web-added"
  fingerprint=$(ssh-keygen -lf "$work/web-added.pub" | cut -d' ' -f2)
  expect_web "ada adds a key in the browser" 201 "\"fingerprint\":\"$fingerprint\"" ada POST /api/keys \
    "$(jq -cn --arg key "$(cat "$work/web-added.pub")" '{key: $key}')"
  kubectl -n "$namespace" get user ada -o jsonpath='{.spec.sshKeys}' | grep -q web-added &&
    pass "the key is in ada's User" || fail "ada's sshKeys: $(kubectl -n "$namespace" get user ada -o jsonpath='{.spec.sshKeys}')"
  expect_web "a key with options is refused" 400 'options' ada POST /api/keys \
    "$(jq -cn --arg key "command=\"true\" $(cat "$work/web-added.pub")" '{key: $key}')"
  eventually "the key added in the browser logs in to ada's workspace" client "$work/web-added" true
  expect_web "ada removes it" 200 '"keys"' ada DELETE "/api/keys/$(jq -rn --arg fp "$fingerprint" '$fp|@uri')"
  eventually "the removed key's login is refused" refused_login "$work/web-added"
  client "$work/client" true >/dev/null 2>&1 && pass "ada's first key still logs in" || fail "ada's first key no longer logs in"

  web_token=$(mint ada-sub "$oidc_audience" 1h)
  web_value=web-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
  out=$(bearer PUT /api/env/E2E_WEB_KEY "{\"value\":\"$web_value\"}")
  [ "$(printf "%s\n" "$out" | tail -1)" = 200 ] && printf "%s\n" "$out" | grep -q '"E2E_WEB_KEY"' &&
    ! printf "%s\n" "$out" | grep -q "$web_value" && pass "a script sets a credential with a bearer token" ||
    fail "PUT /api/env/E2E_WEB_KEY with a bearer token: $out"
  out=$(bearer GET /api/env)
  printf "%s\n" "$out" | grep -q '"names":\[.*"E2E_WEB_KEY"' && ! printf "%s\n" "$out" | grep -q "$web_value" &&
    pass "GET /api/env lists names only" || fail "GET /api/env: $out"
  out=$(bearer GET /api/workspaces)
  [ "$(printf "%s\n" "$out" | tail -1)" = 200 ] && printf "%s\n" "$out" | grep -q "\"name\":\"$workspace\"" &&
    pass "a bearer token lists ada's workspaces" || fail "GET /api/workspaces with a bearer token: $out"
  out=$(curl -s -H "Authorization: Bearer $(mint eve-sub "$oidc_audience" 1h)" -w '\n%{http_code}' "$web_url/api/workspaces")
  [ "$(printf "%s\n" "$out" | tail -1)" = 401 ] && pass "a bearer token for an unmapped identity gets 401" ||
    fail "an unmapped bearer token: $out"
  kubectl -n "$namespace" get secret hatch-env-ada -o jsonpath='{.metadata.labels.hatch\.harville\.dev/owner}' |
    grep -qx ada && pass "hatch-env-ada carries its owner label" || fail "hatch-env-ada has no owner label"
  eventually "a new session in ada's workspace has the credential" session_env E2E_WEB_KEY "$web_value"
  out=$(bearer DELETE /api/env/E2E_WEB_KEY)
  [ "$(printf "%s\n" "$out" | tail -1)" = 200 ] && ! printf "%s\n" "$out" | grep -q E2E_WEB_KEY &&
    pass "a script unsets the credential" || fail "DELETE /api/env/E2E_WEB_KEY: $out"
  eventually "a new session no longer has it" session_env E2E_WEB_KEY unset

  expect_api_refused "the API's ServiceAccount can't kubectl patch hatch-gateway-keys with {}, and gets no key data" \
    'forbidden' patch secret hatch-gateway-keys --type=merge -p '{}'
  # kubectl patch reads the object first, which RBAC refuses before admission sees anything. A server-side apply
  # sends the PATCH itself, so this one reaches the hatch-api-secrets policy.
  printf 'apiVersion: v1\nkind: Secret\nmetadata: {name: hatch-gateway-keys}\n' >"$work/empty-secret.yaml"
  expect_api_refused "admission refuses an empty PATCH of hatch-gateway-keys by the API, and returns no key data" \
    'may create or change only' apply --server-side --validate=false --field-manager=e2e -f "$work/empty-secret.yaml"
  expect_api_refused "admission refuses the API changing a User's quota" 'may change only a User' \
    patch user ada --type=merge -p '{"spec":{"quota":{"workspaces":99}}}'
  for verb in get list watch; do
    [ "$(kubectl -n "$namespace" auth can-i "$verb" secrets --as="system:serviceaccount:$namespace:hatch-api")" = no ] &&
      pass "the API's ServiceAccount can't $verb secrets" || fail "the API's ServiceAccount can $verb secrets"
  done
}

# prove_web_desktop streams ada's desktop through the API, as the web app's noVNC client does, and sees the VNC
# server's banner come back. It uses examples/workspace-desktop.yaml, since the chart's template names the
# published desktop image, not this run's.
prove_web_desktop() {
  if ! start_desktop; then
    fail "the desktop workspace for the stream becomes ready"
    return
  fi
  [ "$(web_stream ada "$desktop" "$web_url")" = 101 ] && grep -q 'RFB 003' "$work/web-stream" &&
    pass "ada's browser streams her desktop through the API to its VNC server" ||
    fail "ada's stream: $(od -c "$work/web-stream" | head -2)"
  [ "$(web_stream ada "$desktop" https://evil.example.com)" = 403 ] && pass "a desktop stream from another site is refused" ||
    fail "a cross-origin desktop stream wasn't refused"
  [ "$(web_stream other "$desktop" "$web_url")" = 404 ] && pass "other can't stream ada's desktop" ||
    fail "other's stream of ada's desktop wasn't refused"
  kubectl -n "$namespace" delete sandbox "$desktop" --wait >/dev/null
}
