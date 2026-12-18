# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh after build.sh, whose registry network it shares. Serves a git repository over HTTP from a
# container on that network, outside isolation.deniedCIDRs, then proves a User saves a template with a repo, branch
# and setup command, makes a workspace from it with one create_workspace call, and finds the branch cloned into
# ~/work and the command run; that a repository that can't be cloned shows as clone-failed in get_workspace and in
# the workspace's log; and that templates are the User's own.

git_server=$cluster-git
git_url=http://$registry_subnet.200:8080

start_git_server() {
  docker rm -f "$git_server" >/dev/null 2>&1 || true
  docker run -d --name "$git_server" --network "$registry_name" --ip "$registry_subnet.200" -u 0 --entrypoint sh \
    "$workspace_image" -c '
      git init -q -b main /tmp/app && cd /tmp/app &&
      git -c user.name=e2e -c user.email=e2e@example.com commit -q --allow-empty -m first &&
      git checkout -q -b feature && echo e2e >feature-only && git add feature-only &&
      git -c user.name=e2e -c user.email=e2e@example.com commit -q -m feature &&
      git clone -q --bare /tmp/app /srv/app.git && git -C /srv/app.git update-server-info &&
      cd /srv && exec python3 -m http.server 8080' >/dev/null
  for _ in $(seq 30); do
    docker exec "$git_server" python3 -c "import urllib.request; urllib.request.urlopen('http://localhost:8080/app.git/info/refs')" \
      >/dev/null 2>&1 && return
    sleep 1
  done
  fail "the git server never answered"
}

prove_templates() {
  step "prove templates: save one with a repo, create from it, and see the clone"
  start_git_server
  template="{\"name\":\"app\",\"image\":\"$workspace_image\",\"disk\":\"1Gi\",\"repo\":\"$git_url/app.git\",\"branch\":\"feature\",\"setup\":\"pwd >~/setup-ran\"}"
  expect_mcp "save_template checks and saves a template" '"name":"app"' "$work/client" save_template "$template"
  expect_mcp "list_templates lists it" "$git_url/app.git" "$work/client" list_templates
  expect_mcp "another User doesn't see it" '"templates":\[\]' "$work/other" list_templates
  expect_mcp_refused "another User can't create from it" 'no template' "$work/other" create_workspace '{"template":"app"}'

  ws=from-template
  expect_mcp "create_workspace makes a workspace from the template in one call" '"repoDir":"app"' "$work/client" \
    create_workspace "{\"name\":\"$ws\",\"template\":\"app\"}"
  expect_mcp "wait_workspace answers ready once the clone and setup are done" '"ready":true' "$work/client" \
    wait_workspace "{\"name\":\"$ws\",\"timeout\":\"5m\"}"
  got=$(ssh_as "$work/client" "$ws" 'cat ~/work/app/feature-only; cat ~/setup-ran; git -C ~/work/app branch --show-current' 2>&1 || true)
  [ "$got" = "$(printf 'e2e\n/home/hatch/work/app\nfeature')" ] &&
    pass "the branch is cloned into ~/work/app and the setup command ran there as the workspace user" ||
    fail "the clone or setup: got '$got'"
  [ "$(sandbox_field "$ws" '{.metadata.annotations.hatch\.harville\.dev/setup-status}')" = ready ] &&
    pass "the idler records the setup status on the Sandbox" || fail "setup status is '$(sandbox_field "$ws" '{.metadata.annotations}')'"
  expect_mcp "delete the workspace made from the template" "\"deleted\":\"$ws\"" "$work/client" delete_workspace "{\"name\":\"$ws\",\"confirm\":\"$ws\"}"

  ws=bad-repo
  expect_mcp "create a workspace whose repo can't be cloned" '"repoDir":"missing"' "$work/client" \
    create_workspace "{\"name\":\"$ws\",\"template\":\"app\",\"repo\":\"$git_url/missing.git\",\"branch\":\"\"}"
  expect_mcp "wait_workspace stops at the failed clone and names the fix" 'Account page' "$work/client" \
    wait_workspace "{\"name\":\"$ws\",\"timeout\":\"5m\"}"
  expect_mcp "get_workspace shows clone-failed" '"setupStatus":"clone-failed"' "$work/client" get_workspace "{\"name\":\"$ws\"}"
  kubectl -n "$namespace" logs "$ws" -c workspace 2>&1 | grep -q 'hatch-setup: could not clone' &&
    pass "the failed clone is in the workspace's log" || fail "the workspace's log lacks the failed clone"
  expect_mcp "delete the workspace whose clone failed" "\"deleted\":\"$ws\"" "$work/client" delete_workspace "{\"name\":\"$ws\",\"confirm\":\"$ws\"}"

  expect_mcp "delete_template deletes it" '"templates":\[\]' "$work/client" delete_template '{"name":"app"}'
  docker rm -f "$git_server" >/dev/null 2>&1 || true
}
