# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves each component's /metrics, /healthz and /readyz from a pod in the
# monitoring namespace, that the NetworkPolicy keeps the metrics ports from other pods, that a wake
# and refused logins move the gateway's counters, that the API counts tool calls, token refusals and
# every workspace, that every component logs JSON, and checks the chart's alert rules with promtool.

monitoring=monitoring
promtool_image=quay.io/prometheus/prometheus:v3.17.0@sha256:6f3b8b7ead4fb2d146b89503b5d244ee51dfa58316badee0fabbbca78c141438

component_ip() {
  kubectl -n "$namespace" get pod -l "app.kubernetes.io/component=$1" --field-selector=status.phase=Running \
    -o jsonpath='{.items[0].status.podIP}'
}

scrape() {
  kubectl -n "$monitoring" exec scraper -- curl -fsS --max-time 5 "http://$(component_ip "$1"):9090$2"
}

# metric prints the value of one series, written as the exposition format writes it, or 0.
metric() {
  scrape "$1" /metrics | awk -v series="$2" '$1 == series { print $2; found = 1 } END { if (!found) print 0 }'
}

# start_scraper runs a pod in the monitoring namespace and records the counters prove_metrics checks.
start_scraper() {
  step "start a scraper in the $monitoring namespace"
  kubectl create namespace "$monitoring" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  kubectl -n "$monitoring" apply -f - >/dev/null <<POD
apiVersion: v1
kind: Pod
metadata: {name: scraper}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: scraper
      image: $workspace_image
      command: [sleep, infinity]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
POD
  kubectl -n "$monitoring" wait --for=condition=Ready pod/scraper --timeout=120s >/dev/null
  wakes_before=$(metric gateway 'hatch_gateway_wake_duration_seconds_count{result="ready"}')
  unproven_before=$(metric gateway 'hatch_gateway_login_refusals_total{reason="unproven",target="workspace"}')
}

more() {
  name=$1
  before=$2
  after=$3
  if [ "$after" -gt "$before" ] 2>/dev/null; then pass "$name ($before -> $after)"; else fail "$name: $before -> $after"; fi
}

at_least_one() {
  value=$(metric "$1" "$2")
  if [ "${value%.*}" -ge 1 ] 2>/dev/null; then pass "$1 reports $2 = $value"; else fail "$1 reports $2 = $value, want at least 1"; fi
}

prove_metrics() {
  step "prove metrics, probes and logs"
  for component in gateway api idler; do
    for path in /healthz /readyz; do
      expect_ok "the $component answers $path" scrape "$component" "$path"
    done
    if scrape "$component" /metrics | grep -q '^hatch_'; then pass "the $component serves hatch metrics"; else fail "the $component serves hatch metrics"; fi
    expect_unreachable control "the $component's metrics port from outside $monitoring" "$(component_ip "$component")" 9090
    first=$(kubectl -n "$namespace" logs "deploy/hatch-$component" --tail=1)
    if printf '%s\n' "$first" | jq -e .msg >/dev/null 2>&1; then pass "the $component logs JSON"; else fail "the $component logs JSON: $first"; fi
  done
  expect_reachable control "the gateway's SSH port beside its metrics policy" "$(component_ip gateway)" 2222

  more "a wake counts in hatch_gateway_wake_duration_seconds{result=\"ready\"}" "$wakes_before" \
    "$(metric gateway 'hatch_gateway_wake_duration_seconds_count{result="ready"}')"
  more "an unsigned key query counts as an unproven refusal" "$unproven_before" \
    "$(metric gateway 'hatch_gateway_login_refusals_total{reason="unproven",target="workspace"}')"
  refused_before=$(metric gateway 'hatch_gateway_login_refusals_total{reason="key_not_authorized",target="workspace"}')
  expect_refused "an unlisted key is refused again" "$work/stranger"
  more "the refused key counts as key_not_authorized" "$refused_before" \
    "$(metric gateway 'hatch_gateway_login_refusals_total{reason="key_not_authorized",target="workspace"}')"

  at_least_one api 'hatch_api_tool_calls_total{result="ok",tool="list_workspaces"}'
  at_least_one api 'hatch_api_tool_calls_total{result="error",tool="get_workspace"}'
  at_least_one api 'hatch_api_http_token_refusals_total{reason="invalid"}'
  at_least_one api 'hatch_api_http_token_refusals_total{reason="unmapped"}'
  if scrape api /metrics | grep -Eq "^hatch_workspace_info\{owner=\"ada\",size=\"[a-z]*\",state=\"running\",workspace=\"$workspace\"\} 1\$"; then
    pass "the api reports $workspace as ada's running workspace"
  else
    fail "the api reports $workspace as ada's running workspace: $(scrape api /metrics | grep '^hatch_workspace_info')"
  fi
  at_least_one api 'hatch_inventory_up'
  if scrape api /metrics | grep -q 'hatch_quota_limit{owner="ada",resource="workspaces"}'; then
    pass "the api reports ada's quota"
  else
    fail "the api reports ada's quota"
  fi
  if scrape api /metrics | grep -v '^#' | grep -Eq 'BEGIN|ssh-(ed25519|rsa)|AAAA[A-Za-z0-9+/]{20}|eyJ'; then
    fail "the api's metrics hold a key or a token"
  else
    pass "the api's metrics hold no key or token"
  fi
  at_least_one idler 'hatch_idler_rounds_total{result="ok"}'

  if out=$(docker run --rm --entrypoint promtool -v "$PWD:/w" -w /w/test/prometheus "$promtool_image" test rules rules_test.yaml 2>&1) &&
    docker run --rm --entrypoint promtool -v "$PWD:/w" -w /w "$promtool_image" check rules charts/hatch/files/prometheus-rules.yaml >/dev/null 2>&1; then
    pass "promtool checks the chart's alert rules and their tests pass"
  else
    fail "promtool: $out"
  fi
}
