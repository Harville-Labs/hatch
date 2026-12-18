# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after web.sh, whose test issuer image, HTTP endpoint and web app it reuses. Runs a second test
# issuer that stands in for a CI platform, trusts its tokens for acme/app on refs/heads/main as ada, and drives the
# GitHub Action (action/hatch.mts with GitHub's environment) and the GitLab path (action/hatch.sh with an ID token):
# create, wait, outputs, the post step's delete, keep for hand-off, and refusals of other repositories, audiences
# and routes.

ci_issuer=http://ci.$oidc_namespace.svc:8080
ci_port=$((port + 102))
ci_job='{"repository":"acme/app","repository_owner":"acme","ref":"refs/heads/main","run_id":"4242","run_attempt":"1"}'

start_ci_issuer() {
  kubectl -n "$oidc_namespace" apply -f - >/dev/null <<YAML
apiVersion: apps/v1
kind: Deployment
metadata: {name: ci}
spec:
  selector: {matchLabels: {app: ci}}
  template:
    metadata: {labels: {app: ci}}
    spec:
      securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: oidc
          image: hatch-e2e-oidc:$tag
          imagePullPolicy: Never
          args: ["$ci_issuer", ":8080"]
          ports: [{name: http, containerPort: 8080}]
          securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
---
apiVersion: v1
kind: Service
metadata: {name: ci}
spec:
  selector: {app: ci}
  ports: [{name: http, port: 8080, targetPort: http}]
YAML
  kubectl -n "$oidc_namespace" rollout status deploy/ci --timeout=120s >/dev/null
  forward_port "$oidc_namespace" ci "$ci_port:8080"
}

# ci_mint audience claims prints a token from the CI stand-in.
ci_mint() {
  curl -sf "http://127.0.0.1:$ci_port/mint?sub=repo:acme/app&ttl=10m&aud=$(jq -rn --arg a "$1" '$a|@uri')&claims=$(jq -rn --arg c "$2" '$c|@uri')"
}

# github_action phase env... runs action/hatch.mts as the GitHub runner runs a step of it, with the job's token
# endpoint pointed at the CI stand-in.
github_action() {
  env GITHUB_ACTIONS=true GITHUB_OUTPUT="$work/ci-output" GITHUB_STATE="$work/ci-state" \
    ACTIONS_ID_TOKEN_REQUEST_URL="http://127.0.0.1:$ci_port/mint?format=actions&sub=repo:acme/app&ttl=5m&claims=$(jq -rn --arg c "$ci_job" '$c|@uri')" \
    ACTIONS_ID_TOKEN_REQUEST_TOKEN=runner-token INPUT_URL="$web_url" "$@" node action/hatch.mts
}

ci_output() { sed -n "s/^$1=//p" "$work/ci-output"; }

# github_post env... runs the action's post step with the state its main step saved.
github_post() {
  github_action STATE_isPost="$(sed -n 's/^isPost=//p' "$work/ci-state")" STATE_name="$(sed -n 's/^name=//p' "$work/ci-state")" "$@"
}

# gitlab_hatch command env... runs action/hatch.sh as a GitLab job does, without the GitHub runner's environment the
# test itself may run in.
gitlab_hatch() {
  command=$1
  shift
  env -u GITHUB_ACTIONS -u GITHUB_OUTPUT -u GITHUB_STATE -u ACTIONS_ID_TOKEN_REQUEST_URL HATCH_URL="$web_url" "$@" \
    sh action/hatch.sh "$command"
}

ci_curl() {
  curl -s -X "$1" -H "Authorization: Bearer $2" -w '\n%{http_code}' "$web_url$3"
}

prove_ci() {
  step "prove CI jobs create and delete workspaces with their identity tokens"
  start_ci_issuer
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s --set-json \
    "api.ci.rules=[{\"issuer\":\"$ci_issuer\",\"claims\":{\"repository\":\"acme/app\",\"ref\":\"refs/heads/main\"},\"user\":\"ada\"}]" >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null
  kill "$(cat "$work/hatch-api-forward.pid")" 2>/dev/null || true
  sleep 1
  forward_port "$namespace" hatch-api "$http_port:80"

  : >"$work/ci-output"
  : >"$work/ci-state"
  if github_action INPUT_NAME=ci-job INPUT_IMAGE="$workspace_image" INPUT_DISK=1Gi INPUT_WAIT=true 'INPUT_WAIT-MINUTES=5' \
    >"$work/ci-action.log" 2>&1; then
    pass "the GitHub Action creates a workspace with the job's token"
  else
    fail "the GitHub Action's main step: $(cat "$work/ci-action.log")"
  fi
  [ "$(ci_output name)" = ci-job ] && [ "$(ci_output ready)" = true ] && ci_output ssh | grep -q 'ci-job@' &&
    [ "$(ci_output page)" = "$web_url/workspaces/ci-job" ] &&
    pass "its outputs name the running workspace, its page and its ssh command" || fail "outputs: $(cat "$work/ci-output")"
  [ "$(sandbox_field ci-job '{.metadata.labels.hatch\.harville\.dev/owner}')" = ada ] &&
    pass "the job's workspace belongs to the User its rule names" || fail "owner: $(sandbox_field ci-job '{.metadata.labels}')"
  kubectl -n "$namespace" logs deploy/hatch-api | grep '"msg":"CI request"' | grep '"repository":"acme/app"' |
    grep -q '"run_id":"4242"' && pass "the API logs the job's requests with its repository and run" ||
    fail "no CI request log line with the repository and run"

  if github_post >"$work/ci-post.log" 2>&1 && kubectl -n "$namespace" wait --for=delete sandbox/ci-job --timeout=60s >/dev/null; then
    pass "the post step deletes the workspace"
  else
    fail "the post step: $(cat "$work/ci-post.log")"
  fi

  : >"$work/ci-output"
  : >"$work/ci-state"
  github_action INPUT_NAME=ci-keep INPUT_IMAGE="$workspace_image" INPUT_DISK=1Gi INPUT_WAIT=false >"$work/ci-action.log" 2>&1 ||
    fail "the GitHub Action's main step with keep: $(cat "$work/ci-action.log")"
  github_post INPUT_KEEP=true >"$work/ci-post.log" 2>&1
  sandbox_field ci-keep '{.metadata.name}' | grep -qx ci-keep && grep -q 'keeping workspace ci-keep' "$work/ci-post.log" &&
    pass "keep: true leaves the workspace for hand-off" || fail "keep: $(cat "$work/ci-post.log")"

  gitlab_token=$(ci_mint "$web_url" "$ci_job")
  if gitlab_hatch delete HATCH_ID_TOKEN="$gitlab_token" HATCH_NAME=ci-keep >"$work/ci-gitlab.log" 2>&1 &&
    kubectl -n "$namespace" wait --for=delete sandbox/ci-keep --timeout=60s >/dev/null; then
    pass "an ID token in HATCH_ID_TOKEN, as GitLab gives it, deletes the kept workspace"
  else
    fail "GitLab delete: $(cat "$work/ci-gitlab.log")"
  fi
  gitlab_hatch delete HATCH_ID_TOKEN="$gitlab_token" HATCH_NAME=ci-keep >"$work/ci-gitlab.log" 2>&1 &&
    grep -q 'already gone' "$work/ci-gitlab.log" && pass "deleting a workspace that is already gone succeeds" ||
    fail "a second delete: $(cat "$work/ci-gitlab.log")"
  gitlab_hatch create HATCH_ID_TOKEN="$gitlab_token" HATCH_NAME=ci-gl HATCH_IMAGE="$workspace_image" HATCH_DISK=1Gi \
    HATCH_WAIT=false >"$work/ci-gitlab.env" 2>"$work/ci-gitlab.log"
  # shellcheck disable=SC1091 # the file is written above
  if (. "$work/ci-gitlab.env" && [ "$HATCH_NAME" = ci-gl ] && echo "$HATCH_SSH" | grep -q 'ci-gl@'); then
    pass "the GitLab path prints outputs a job can source"
  else
    fail "GitLab create: $(cat "$work/ci-gitlab.env" "$work/ci-gitlab.log")"
  fi

  other_repo=$(ci_mint "$web_url" '{"repository":"evil/app","ref":"refs/heads/main"}')
  if gitlab_hatch create HATCH_ID_TOKEN="$other_repo" HATCH_NAME=ci-evil HATCH_IMAGE="$workspace_image" HATCH_WAIT=false \
    >/dev/null 2>"$work/ci-refused.log"; then
    fail "a job from another repository created a workspace"
  elif grep -q 'no rule that trusts this job' "$work/ci-refused.log"; then
    pass "a job from another repository is refused with what to fix"
  else
    fail "another repository: $(cat "$work/ci-refused.log")"
  fi
  [ "$(ci_curl GET "$(ci_mint "$web_url" '{"repository":"acme/app","ref":"refs/heads/dev"}')" /api/workspaces | tail -1)" = 401 ] &&
    pass "a job on another ref gets 401" || fail "another ref wasn't refused"
  [ "$(ci_curl GET "$(ci_mint hatch-e2e "$ci_job")" /api/workspaces | tail -1)" = 401 ] &&
    pass "a job token for another audience gets 401" || fail "another audience wasn't refused"
  [ "$(ci_curl GET "$gitlab_token" /api/keys | tail -1)" = 403 ] && [ "$(ci_curl GET "$gitlab_token" /api/env | tail -1)" = 403 ] &&
    pass "a job's token can't read or change its User's keys or credentials" || fail "a job's token reached /api/keys or /api/env"
  out=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $gitlab_token" -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' --data '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' "$mcp_url")
  [ "$out" = 401 ] && pass "the MCP endpoint refuses a job's token" || fail "POST /mcp with a job's token: $out"
  kubectl -n "$namespace" delete sandbox ci-gl --ignore-not-found --wait >/dev/null
}
