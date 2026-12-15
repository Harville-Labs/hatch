# shellcheck shell=sh disable=SC2016,SC2154 # workspace-smoke.sh sets the variables this file reads, then sources it; single-quoted strings are scripts for the container's shell
# Sourced by workspace-smoke.sh. Links GitHub and GitLab from login containers the way a login pod does: hatch-login
# runs hatch-forge, which runs stand-in gh and glab that print what the real CLIs print. It proves hatch-login shows gh's
# device code and the account, that a GitLab token is checked for its scopes and never logged, that the shared
# directory a link leaves makes the real gh and git in another container signed in, and that logout clears it.

forge_container=hatch-forge-smoke-$$
forge_port=${HATCH_SMOKE_FORGE_PORT:-8227}

forge_standins() {
  mkdir -p "$work/forge/bin" "$work/forge/state" "$work/forge/github" "$work/forge/gitlab"
  cat >"$work/forge/bin/gh" <<'GH'
#!/bin/bash
set -eu
echo "gh $*" >>/opt/state/gh-calls
case "$1 $2" in
  "auth login")
    echo '! Failed to copy one-time code to clipboard' >&2
    echo '  No clipboard utilities available. Please install xsel, xclip, wl-clipboard or Termux:API add-on for termux-clipboard-get/set.' >&2
    echo '! First copy your one-time code: 4F2A-9C1B' >&2
    echo 'Open this URL to continue in your web browser: https://github.com/login/device' >&2
    until [ -e /opt/state/approved ]; do sleep 0.2; done
    printf 'github.com:\n    users:\n        octo-smoke:\n            oauth_token: gho_smoke\n    git_protocol: https\n    oauth_token: gho_smoke\n    user: octo-smoke\n' >"$HOME/.config/gh/hosts.yml"
    echo '✓ Authentication complete.' >&2
    ;;
  "auth setup-git")
    git config --global credential.https://github.com.helper ''
    git config --global --add credential.https://github.com.helper '!/usr/local/bin/gh auth git-credential'
    ;;
  "api --hostname") echo '{"login":"octo-smoke","id":42,"name":null,"email":null}' ;;
  "auth logout") rm -f "$HOME/.config/gh/hosts.yml"; echo '✓ Logged out of github.com account octo-smoke' ;;
  *) exit 1 ;;
esac
GH
  cat >"$work/forge/bin/glab" <<'GLAB'
#!/bin/bash
set -eu
echo "glab $*" | sed 's/glpat-[A-Za-z0-9-]*/[token]/g' >>/opt/state/glab-calls
token=${GITLAB_TOKEN:-}
case "$*" in
  "api --hostname gitlab.example.com user")
    case $token in glpat-smoke-*) echo '{"username":"ada.smoke","id":7,"name":"Ada","commit_email":"","public_email":null}' ;; *) exit 1 ;; esac ;;
  "api --hostname gitlab.example.com personal_access_tokens/self")
    case $token in glpat-smoke-good) echo '{"scopes":["api","write_repository"]}' ;; *) echo '{"scopes":["read_api"]}' ;; esac ;;
  "auth login --hostname gitlab.example.com --stdin "*)
    token=$(cat)
    printf 'hosts:\n  gitlab.example.com:\n    token: %s\n' "$token" >"$HOME/.config/glab-cli/config.yml"
    git config --global credential.https://gitlab.example.com.helper ''
    git config --global --add credential.https://gitlab.example.com.helper '!/usr/local/bin/glab auth git-credential'
    ;;
  "config set --global check_update false") ;;
  "config get token --host gitlab.example.com") sed -n 's/^    token: //p' "$HOME/.config/glab-cli/config.yml" ;;
  "api --hostname gitlab.example.com --method DELETE personal_access_tokens/self") echo "revoked $token" >>/opt/state/revoked ;;
  "auth logout --hostname gitlab.example.com") rm -f "$HOME/.config/glab-cli/config.yml" ;;
  *) exit 1 ;;
esac
GLAB
  chmod +x "$work/forge/bin/gh" "$work/forge/bin/glab"
  docker run --rm -u 0 -v "$work:/w" --entrypoint sh "$image" -c 'chown -R 1000:1000 /w/forge && chmod 0777 /w/forge/state'
}

# forge_run runs the image with the stand-ins first on PATH and forge's shared directory as its config directory.
forge_run() {
  forge=$1 dir=$2
  shift 2
  docker run --rm -e PATH=/opt/fake:/usr/local/bin:/usr/bin:/bin -v "$work/forge/bin:/opt/fake:ro" -v "$work/forge/state:/opt/state" \
    -v "$work/forge/$forge:/home/hatch/.config/$dir" --entrypoint /usr/bin/tini "$image" -- "$@"
}

forge_login() {
  forge=$1 dir=$2
  shift 2
  docker rm -f "$forge_container" >/dev/null 2>&1 || true
  docker run -d --name "$forge_container" -p "127.0.0.1:$forge_port:8224" -e HATCH_LOGIN_TOKEN=smoke-token \
    -e PATH=/opt/fake:/usr/local/bin:/usr/bin:/bin -v "$work/forge/bin:/opt/fake:ro" -v "$work/forge/state:/opt/state" \
    -v "$work/forge/$forge:/home/hatch/.config/$dir" --entrypoint /usr/bin/tini "$image" -- \
    hatch-login --forge "$forge" -- hatch-forge login "$@" >/dev/null
  for _ in $(seq 20); do
    if forge_api "http://127.0.0.1:$forge_port/" 2>/dev/null | jq -e '.url' >/dev/null; then return; fi
    sleep 0.5
  done
}

forge_api() {
  curl -fsS -H 'Authorization: Bearer smoke-token' "$@"
}

forge_status() {
  for _ in $(seq 20); do
    if forge_api "http://127.0.0.1:$forge_port/" | jq -e "$1" >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  forge_api "http://127.0.0.1:$forge_port/"
  return 1
}

prove_forges() {
  forge_standins

  forge_login github gh github github.com repo,read:org,gist,workflow
  expect_ok "hatch-login shows the device code gh prints before its URL" forge_status \
    '.state == "pending" and .url == "https://github.com/login/device" and .userCode == "4F2A-9C1B"'
  touch "$work/forge/state/approved"
  expect_ok "once the code is approved, hatch-login reports the account hatch-forge linked" forge_status \
    '.state == "loggedIn" and .account == "octo-smoke" and (.userCode | not)'
  expect_ok "hatch-forge asks gh for a plain-text, non-expiring token with the four scopes" grep -q \
    'gh auth login --web --clipboard=false --hostname github.com --git-protocol https --insecure-storage --expiring=false --scopes repo,read:org,gist,workflow' \
    "$work/forge/state/gh-calls"
  if docker logs "$forge_container" 2>&1 | grep -q '4F2A-9C1B'; then fail "hatch-login never logs the device code"; else pass "hatch-login never logs the device code"; fi
  expect_ok "another workspace's real gh and git use the shared link, with the noreply email for a private one" \
    forge_run github gh sh -c 'PATH=/usr/local/bin:/usr/bin:/bin
      test "$(gh auth token --hostname github.com)" = gho_smoke &&
      test "$(git config --get-all credential.https://github.com.helper | tail -n 1)" = "!/usr/local/bin/gh auth git-credential" &&
      printf "protocol=https\nhost=github.com\n\n" | git credential fill | grep -qx password=gho_smoke &&
      test "$(git config user.name)" = octo-smoke && test "$(git config user.email)" = 42+octo-smoke@users.noreply.github.com'

  forge_login gitlab glab-cli gitlab gitlab.example.com api,write_repository
  expect_ok "GitLab's sign-in page is its token page, with the scopes filled in" forge_status \
    '.state == "pending" and .url == "https://gitlab.example.com/-/user_settings/personal_access_tokens?name=hatch&description=Linked+by+hatch&scopes=api,write_repository"'
  expect_ok "a token without the scopes fails, naming the one it lacks and never the token" sh -c \
    "curl -fsS -H 'Authorization: Bearer smoke-token' -d '{\"code\":\"glpat-smoke-narrow\"}' http://127.0.0.1:$forge_port/code |
     jq -e '.state == \"failed\" and (.message | contains(\"api scope\")) and (tostring | contains(\"glpat\") | not)'"
  forge_login gitlab glab-cli gitlab gitlab.example.com api,write_repository
  expect_ok "a token with the scopes links GitLab as its account" sh -c \
    "curl -fsS -H 'Authorization: Bearer smoke-token' -d '{\"code\":\"glpat-smoke-good\"}' http://127.0.0.1:$forge_port/code |
     jq -e '.state == \"loggedIn\" and .account == \"ada.smoke\"'"
  if docker logs "$forge_container" 2>&1 | grep -q 'glpat-smoke'; then fail "hatch-login never logs the token"; else pass "hatch-login never logs the token"; fi
  expect_ok "glab got the token on stdin, never as an argument" sh -c \
    "grep -q 'glab auth login --hostname gitlab.example.com --stdin' $work/forge/state/glab-calls && ! grep -q glpat $work/forge/state/glab-calls"
  expect_ok "another workspace's git uses glab for gitlab.example.com, with GitLab's noreply email" \
    forge_run gitlab glab-cli sh -c '
      test "$(git config --get-all credential.https://gitlab.example.com.helper | tail -n 1)" = "!/usr/local/bin/glab auth git-credential" &&
      test "$(git config user.name)" = Ada && test "$(git config user.email)" = 7-ada.smoke@users.noreply.gitlab.example.com'
  expect_ok "when both are linked, a commit uses the GitHub identity" sh -c \
    "test \"\$($(command -v docker) run --rm -v $work/forge/github:/home/hatch/.config/gh -v $work/forge/gitlab:/home/hatch/.config/glab-cli \
       --entrypoint git $image config user.email)\" = 42+octo-smoke@users.noreply.github.com"
  docker rm -f "$forge_container" >/dev/null

  expect_ok "hatch-forge logout revokes the GitLab token and leaves no login or git config" sh -c \
    "$(command -v docker) run --rm -e PATH=/opt/fake:/usr/local/bin:/usr/bin:/bin -v $work/forge/bin:/opt/fake:ro -v $work/forge/state:/opt/state \
       -v $work/forge/gitlab:/home/hatch/.config/glab-cli --entrypoint /usr/bin/tini $image -- hatch-forge logout gitlab gitlab.example.com &&
     grep -qx 'revoked glpat-smoke-good' $work/forge/state/revoked &&
     test ! -e $work/forge/gitlab/config.yml && test ! -e $work/forge/gitlab/hatch.gitconfig"
  expect_ok "hatch-forge logout signs gh out and leaves no git config" sh -c \
    "$(command -v docker) run --rm -e PATH=/opt/fake:/usr/local/bin:/usr/bin:/bin -v $work/forge/bin:/opt/fake:ro -v $work/forge/state:/opt/state \
       -v $work/forge/github:/home/hatch/.config/gh --entrypoint /usr/bin/tini $image -- hatch-forge logout github github.com >/dev/null &&
     test ! -e $work/forge/github/hosts.yml && test ! -e $work/forge/github/hatch.gitconfig"
}
