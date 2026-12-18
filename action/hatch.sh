#!/bin/sh
# Creates or deletes a hatch workspace from a CI job, authenticated by the job's own identity token, so the
# repository stores no secret. The GitHub Action (action.yml) and the GitLab CI template (gitlab/hatch.yml) both run
# it. Needs curl and jq.
#
#   hatch.sh create   makes a workspace, waits for it, and writes its outputs
#   hatch.sh delete   deletes the workspace HATCH_NAME names; one already gone is no error
#
# HATCH_URL is the hatch API's URL, such as https://hatch.example.com; the token's audience must be exactly it. The
# token is HATCH_ID_TOKEN (GitLab's id_tokens), or else one GitHub Actions mints for the job (permissions: id-token:
# write). create reads HATCH_NAME, HATCH_IMAGE, HATCH_SIZE, HATCH_DISK, HATCH_TTL, HATCH_ARCH, HATCH_DOCKER,
# HATCH_DESKTOP, HATCH_REMOTE_CONTROL (comma-separated), HATCH_WAIT (true or false) and HATCH_WAIT_MINUTES. It
# writes name, page, ssh, ready, next, remote-control-url and remote-control-name to $GITHUB_OUTPUT on GitHub,
# and otherwise prints them to stdout as HATCH_<NAME>='value' lines that sh can source.
set -eu

die() {
  if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::error::hatch: $*" >&2; else echo "hatch: $*" >&2; fi
  exit 1
}

for tool in curl jq; do
  command -v "$tool" >/dev/null || die "$tool is missing; install it in the job's image"
done
url=${HATCH_URL:-}
url=${url%/}
case $url in
  https://* | http://*) ;;
  *) die "set url to the hatch API's URL, such as https://hatch.example.com" ;;
esac

id_token() {
  if [ -n "${HATCH_ID_TOKEN:-}" ]; then
    printf '%s' "$HATCH_ID_TOKEN"
  elif [ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ]; then
    printf 'Authorization: bearer %s\n' "$ACTIONS_ID_TOKEN_REQUEST_TOKEN" |
      curl -fsS -H @- "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=$(jq -rn --arg u "$url" '$u|@uri')" | jq -r .value
  else
    die "the job has no identity token: on GitHub Actions give the job 'permissions: id-token: write'; on GitLab CI add 'id_tokens: HATCH_ID_TOKEN: aud: $url'"
  fi
}

# api method path [body] prints the answer's body, or stops with the API's error. A fresh token for every call
# outlives GitHub's short-lived ones.
api() {
  method=$1
  path=$2
  data=${3:-}
  token=$(id_token) || exit 1
  [ -n "$token" ] && [ "$token" != null ] || die "the CI platform returned no identity token"
  set -- -sS -X "$method" -H @- -H 'Content-Type: application/json' -w '\n%{http_code}'
  if [ -n "$data" ]; then set -- "$@" --data "$data"; fi
  answer=$(printf 'Authorization: Bearer %s\n' "$token" | curl "$@" "$url$path") || die "couldn't reach $url"
  status=$(printf '%s\n' "$answer" | tail -n 1)
  body=$(printf '%s\n' "$answer" | sed '$d')
  case $status in
    2??) printf '%s\n' "$body" ;;
    404) return 4 ;;
    401) die "$method $path: 401. hatch has no rule that trusts this job; an operator adds one to the chart's api.ci.rules (see docs/use/ci.md)" ;;
    *) die "$method $path: $status $(printf '%s' "$body" | jq -r '.error // .' 2>/dev/null || printf '%s' "$body")" ;;
  esac
}

output() {
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    printf '%s=%s\n' "$1" "$2" >>"$GITHUB_OUTPUT"
  else
    printf "HATCH_%s='%s'\n" "$(printf '%s' "$1" | tr 'a-z-' 'A-Z_')" "$(printf '%s' "$2" | sed "s/'/'\\\\''/g")"
  fi
}

create() {
  body=$(jq -cn --arg name "${HATCH_NAME:-}" --arg image "${HATCH_IMAGE:-}" --arg size "${HATCH_SIZE:-}" \
    --arg disk "${HATCH_DISK:-}" --arg ttl "${HATCH_TTL:-}" --arg arch "${HATCH_ARCH:-}" \
    --arg docker "${HATCH_DOCKER:-false}" --arg desktop "${HATCH_DESKTOP:-false}" --arg rc "${HATCH_REMOTE_CONTROL:-}" \
    '{name: $name, image: $image, size: $size, disk: $disk, ttl: $ttl, arch: $arch,
      docker: ($docker == "true"), desktop: ($desktop == "true"),
      remoteControl: ($rc | split(",") | map(gsub("\\s"; "")) | map(select(. != "")))}
     | with_entries(select(.value != "" and .value != false and .value != []))')
  created=$(api POST /api/workspaces "$body")
  name=$(printf '%s' "$created" | jq -r .name)
  [ -z "${GITHUB_STATE:-}" ] || printf 'name=%s\n' "$name" >>"$GITHUB_STATE"
  output name "$name"
  output page "$url/workspaces/$name"
  echo "hatch: created workspace $name: $url/workspaces/$name" >&2

  waited=$(printf '%s' "$created" | jq -c '{workspace: ., ready: false, next: "not waited for"}')
  if [ "${HATCH_WAIT:-true}" = true ]; then
    minutes=${HATCH_WAIT_MINUTES:-10}
    case $minutes in '' | *[!0-9]*) die "wait-minutes must be a whole number of minutes, such as 10" ;; esac
    deadline=$(($(date +%s) + minutes * 60))
    while :; do
      waited=$(api GET "/api/workspaces/$name/wait?timeout=50s")
      case $(printf '%s' "$waited" | jq -r .next) in
        "still not ready"*) [ "$(date +%s)" -lt "$deadline" ] || break ;;
        *) break ;;
      esac
    done
  fi
  output ssh "$(printf '%s' "$waited" | jq -r .workspace.ssh)"
  output ready "$(printf '%s' "$waited" | jq -r .ready)"
  output next "$(printf '%s' "$waited" | jq -r '.next | gsub("\n"; " ")')"
  output remote-control-url "$(printf '%s' "$waited" | jq -r '[.remoteControl[]?.remoteControlUrl // empty][0] // ""')"
  output remote-control-name "$(printf '%s' "$waited" | jq -r '[.remoteControl[]?.remoteControlName // empty][0] // ""')"
  echo "hatch: $name: $(printf '%s' "$waited" | jq -r .next)" >&2
}

delete() {
  name=${HATCH_NAME:-}
  [ -n "$name" ] || die "set HATCH_NAME to the workspace to delete"
  if api DELETE "/api/workspaces/$name?confirm=$name" >/dev/null; then
    echo "hatch: deleted workspace $name" >&2
  elif [ $? = 4 ]; then
    echo "hatch: workspace $name is already gone" >&2
  else
    exit 1
  fi
}

case ${1:-} in
  create) create ;;
  delete) delete ;;
  *) die "usage: hatch.sh create|delete" ;;
esac
