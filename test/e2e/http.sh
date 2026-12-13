# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Turns on the hatch API's Streamable HTTP endpoint against a test OpenID Connect issuer
# (test/e2e/oidc) running in the cluster, and drives it with the Go SDK's MCP client and curl: one User's token
# acts as that User only, and missing, expired, wrong-audience and unmapped tokens are refused.

oidc_namespace=hatch-e2e-oidc
oidc_issuer=http://oidc.$oidc_namespace.svc:8080
oidc_audience=hatch-e2e
http_port=$((port + 100))
mint_port=$((port + 101))
mcp_url=http://127.0.0.1:$http_port/mcp
oidc_client_secret=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')

forward_port() {
  kubectl -n "$1" port-forward "svc/$2" "$3" >"$work/$2-forward.log" 2>&1 &
  forward="$forward $!"
  echo "$!" >"$work/$2-forward.pid"
  for _ in $(seq 30); do
    grep -q Forwarding "$work/$2-forward.log" && return
    sleep 1
  done
}

start_oidc() {
  oidc_image=hatch-e2e-oidc:$tag
  mkdir -p "$work/oidc"
  CGO_ENABLED=0 GOOS=linux GOARCH=$(go env GOARCH) go build -o "$work/oidc/oidc" ./test/e2e/oidc
  {
    grep '^FROM gcr.io/distroless/' images/api/Dockerfile
    echo 'COPY oidc /oidc'
    echo 'ENTRYPOINT ["/oidc"]'
  } >"$work/oidc/Dockerfile"
  docker build -q -t "$oidc_image" "$work/oidc" >/dev/null
  "$kind" load docker-image --name "$cluster" "$oidc_image"
  kubectl create namespace "$oidc_namespace" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  kubectl -n "$oidc_namespace" apply -f - >/dev/null <<YAML
apiVersion: apps/v1
kind: Deployment
metadata: {name: oidc}
spec:
  selector: {matchLabels: {app: oidc}}
  template:
    metadata: {labels: {app: oidc}}
    spec:
      securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: oidc
          image: $oidc_image
          imagePullPolicy: Never
          args: ["$oidc_issuer", ":8080", "http://127.0.0.1:$mint_port"]
          env:
            - {name: OIDC_CLIENT_ID, value: "$oidc_audience"}
            - {name: OIDC_CLIENT_SECRET, value: "$oidc_client_secret"}
          ports: [{name: http, containerPort: 8080}]
          securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
---
apiVersion: v1
kind: Service
metadata: {name: oidc}
spec:
  selector: {app: oidc}
  ports: [{name: http, port: 8080, targetPort: http}]
YAML
  kubectl -n "$oidc_namespace" rollout status deploy/oidc --timeout=120s >/dev/null
}

mint() {
  curl -sf "http://127.0.0.1:$mint_port/mint?sub=$1&aud=$2&ttl=$3"
}

mcp_http() {
  mcp_http_args=${3:-'{}'}
  HATCH_MCP_TOKEN=$1 "$work/mcp" "$2" "$mcp_http_args" --url "$mcp_url"
}

expect_http() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp_http "$@" 2>&1) && echo "$out" | grep -q "$pattern"; then pass "$name"; else fail "$name: $out"; fi
}

expect_http_refused() {
  name=$1
  pattern=$2
  shift 2
  if out=$(mcp_http "$@" 2>&1); then
    fail "$name: the call succeeded: $out"
  elif echo "$out" | grep -q "$pattern"; then
    pass "$name"
  else
    fail "$name: $out"
  fi
}

# expect_401 checks the raw answer: 401 with a challenge that points at the resource metadata.
expect_401() {
  name=$1
  shift
  headers=$(curl -s -o /dev/null -D - -X POST -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' "$@" \
    --data '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' "$mcp_url" | tr -d '\r')
  if echo "$headers" | head -1 | grep -q ' 401' &&
    echo "$headers" | grep -qi "^www-authenticate: Bearer.*resource_metadata=\"http://127.0.0.1:$http_port/.well-known/oauth-protected-resource/mcp\""; then
    pass "$name"
  else
    fail "$name: $headers"
  fi
}

prove_http() {
  step "prove the MCP server over Streamable HTTP with OAuth"
  start_oidc
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set api.http.enabled=true --set api.http.issuer="$oidc_issuer" --set api.http.audience="$oidc_audience" \
    --set api.http.url="$mcp_url" --set api.http.ingress.enabled=false >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  for who in ada other; do
    kubectl -n "$namespace" patch user "$who" --type=merge \
      -p "{\"spec\":{\"oidc\":{\"issuer\":\"$oidc_issuer\",\"subject\":\"$who-sub\"}}}" >/dev/null
  done
  forward_port "$oidc_namespace" oidc "$mint_port:8080"
  forward_port "$namespace" hatch-api "$http_port:80"

  metadata=$(curl -sf "http://127.0.0.1:$http_port/.well-known/oauth-protected-resource/mcp")
  printf "%s\n" "$metadata" | jq -e --arg url "$mcp_url" --arg issuer "$oidc_issuer" \
    '.resource == $url and .authorization_servers == [$issuer]' >/dev/null &&
    pass "the protected resource metadata names the endpoint and the issuer" || fail "resource metadata: $metadata"

  ada=$(mint ada-sub "$oidc_audience" 1h)
  other=$(mint other-sub "$oidc_audience" 1h)
  expect_http "a User's token lists that User's workspaces" '"name":"dev"' "$ada" list_workspaces
  expect_http "a User's token creates a workspace" '"name":"web"' "$ada" create_workspace \
    "{\"name\":\"web\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\"}"
  [ "$(sandbox_field web '{.metadata.labels.hatch\.harville\.dev/owner}')" = ada ] &&
    pass "the workspace made over HTTP belongs to the token's User" || fail "owner label: $(sandbox_field web '{.metadata.labels}')"

  if mcp_http "$other" list_workspaces | grep -q '"name":"web"'; then
    fail "another User's token lists the workspace"
  else
    pass "another User's token doesn't list the workspace"
  fi
  expect_http_refused "another User's token can't get the workspace" 'no workspace with that name' \
    "$other" get_workspace '{"name":"web"}'
  expect_http_refused "another User's token can't delete the workspace" 'no workspace with that name' \
    "$other" delete_workspace '{"name":"web","confirm":"web"}'
  sandbox_field web '{.metadata.name}' | grep -qx web && pass "the workspace survives the other User's delete" ||
    fail "the workspace is gone after another User's delete"

  expect_http_refused "a request without a token is refused" 'Unauthorized\|401' "" list_workspaces
  expect_http_refused "an expired token is refused" 'Unauthorized\|401' "$(mint ada-sub "$oidc_audience" -1h)" list_workspaces
  expect_http_refused "a token for another audience is refused" 'Unauthorized\|401' "$(mint ada-sub someone-else 1h)" list_workspaces
  expect_http_refused "a token for an unmapped identity is refused" 'Unauthorized\|401' "$(mint eve-sub "$oidc_audience" 1h)" list_workspaces
  expect_401 "no token gets 401 with a challenge naming the resource metadata"
  expect_401 "an unmapped identity gets the same 401" -H "Authorization: Bearer $(mint eve-sub "$oidc_audience" 1h)"

  [ "$(kubectl auth can-i get secrets -n "$namespace" --as "system:serviceaccount:$namespace:hatch-api")" = no ] &&
    pass "the hatch API still can't read Secrets" || fail "the hatch API may get Secrets"

  expect_http "the owner's token deletes the workspace" '"deleted":"web"' "$ada" delete_workspace '{"name":"web","confirm":"web"}'
  kubectl -n "$namespace" wait --for=delete sandbox/web --timeout=60s >/dev/null &&
    pass "the Sandbox deleted over HTTP is gone" || fail "sandbox/web still exists"
}
