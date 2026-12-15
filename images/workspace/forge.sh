#!/bin/bash
# hatch-forge login github|gitlab <host> <scopes>
# hatch-forge logout github|gitlab <host>
# Runs in a User's login pod, where ~/.config/gh and ~/.config/glab-cli are the User's shared login directories, so a
# link reaches every workspace. Login leaves the CLI's token there and hatch.gitconfig beside it, which the image's
# /etc/gitconfig includes: the CLI as git's credential helper for the host, and the account's commit identity.
# hatch-login reads what login prints: gh's device code and URL, or GitLab's token page, and last
# `Linked as @<user> on <host>.` A GitLab token is the one line on stdin, never printed or passed as an argument.
set -euo pipefail

usage() {
  echo "usage: hatch-forge login github|gitlab <host> <scopes>, or hatch-forge logout github|gitlab <host>" >&2
  exit 2
}
[ "$#" -ge 3 ] || usage
action=$1 forge=$2 host=$3 scopes=${4:-}
case $forge in
  github) config=$HOME/.config/gh ;;
  gitlab) config=$HOME/.config/glab-cli ;;
  *) usage ;;
esac
gitconfig=$config/hatch.gitconfig
mkdir -p "$config"

identity() {
  git config --file "$gitconfig" user.name "$1"
  git config --file "$gitconfig" user.email "$2"
}

github_login() {
  gh auth login --web --clipboard=false --hostname "$host" --git-protocol https --insecure-storage --expiring=false \
    --scopes "$scopes" </dev/null
  rm -f "$gitconfig"
  GIT_CONFIG_GLOBAL=$gitconfig gh auth setup-git --hostname "$host" >/dev/null
  user=$(gh api --hostname "$host" user)
  identity "$(jq -r 'if (.name // "") != "" then .name else .login end' <<<"$user")" \
    "$(jq -r --arg host "$host" 'if (.email // "") != "" then .email else "\(.id)+\(.login)@users.noreply.\($host)" end' <<<"$user")"
  echo "Linked as @$(jq -r .login <<<"$user") on $host."
}

gitlab_login() {
  echo "Make a token with the ${scopes//,/ and } scopes at https://$host/-/user_settings/personal_access_tokens?name=hatch&description=Linked+by+hatch&scopes=$scopes"
  IFS= read -r token || true
  if ! user=$(GITLAB_TOKEN=$token glab api --hostname "$host" user 2>/dev/null); then
    echo "GitLab at $host refused the token. Make a new one on the token page and paste all of it."
    exit 1
  fi
  granted=$(GITLAB_TOKEN=$token glab api --hostname "$host" personal_access_tokens/self 2>/dev/null | jq -r '.scopes | join(",")') ||
    granted=
  for scope in ${scopes//,/ }; do
    case ",$granted," in
      *",$scope,"*) ;;
      *)
        echo "The token doesn't have the $scope scope. Make one with ${scopes//,/ and } and paste it."
        exit 1
        ;;
    esac
  done
  rm -f "$gitconfig"
  printf '%s' "$token" | GIT_CONFIG_GLOBAL=$gitconfig glab auth login --hostname "$host" --stdin --git-protocol https \
    --api-protocol https --insecure-storage --setup-git-credential-helper >/dev/null 2>&1
  glab config set --global check_update false >/dev/null 2>&1 || true
  identity "$(jq -r 'if (.name // "") != "" then .name else .username end' <<<"$user")" \
    "$(jq -r --arg host "$host" '. as $u | [.commit_email, .public_email] | map(select((. // "") != "")) |
      first // "\($u.id)-\($u.username)@users.noreply.\($host)"' <<<"$user")"
  echo "Linked as @$(jq -r .username <<<"$user") on $host."
}

github_logout() {
  if ! gh auth logout --hostname "$host"; then
    echo "GitHub didn't confirm it revoked the token; revoke GitHub CLI at https://$host/settings/applications."
    gh auth logout --hostname "$host" --no-revoke || true
  fi
  rm -f "$gitconfig"
}

gitlab_logout() {
  token=$(glab config get token --host "$host" 2>/dev/null || true)
  if [ -n "$token" ] && ! GITLAB_TOKEN=$token glab api --hostname "$host" --method DELETE personal_access_tokens/self >/dev/null 2>&1; then
    echo "GitLab didn't revoke the token; revoke it at https://$host/-/user_settings/personal_access_tokens."
  fi
  glab auth logout --hostname "$host" >/dev/null 2>&1 || true
  rm -f "$gitconfig"
}

case $action in
  login) "${forge}_login" ;;
  logout) "${forge}_logout" ;;
  *) usage ;;
esac
