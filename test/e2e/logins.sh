# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh, which runs it last because it turns logins on. Proves two of ada's workspaces share one
# ~/.claude/.credentials.json through hatch-login-ada, that update_workspace gives an existing workspace the shared
# login and moves its own login there, and that admission keeps the claim to ada's pods and the API to login claims,
# whose annotations alone it may change. The browser login's pod isn't run here: it uses the chart template's
# workspace image, :latest, which kind would pull from the registry instead of this build.
# It first sets isolation.runtimeClassName back to empty, as docker.sh leaves it, so dev, which has none, can start.
# A hostPath PersistentVolume stands in for a ReadWriteMany volume on kind's one node; admission refuses hostPath on
# pods, not on volumes.

login_pod() {
  cat <<POD
apiVersion: v1
kind: Pod
metadata: {name: login-probe, labels: {hatch.harville.dev/owner: $1}}
spec:
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 1000, seccompProfile: {type: RuntimeDefault}}
  containers: [{name: c, image: $workspace_image, securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}}]
  volumes: [{name: login, persistentVolumeClaim: {claimName: hatch-login-ada}}]
POD
}

api_claim() {
  cat <<PVC
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: hatch-login-$1
  labels: {hatch.harville.dev/owner: $2}
  ownerReferences: [{apiVersion: hatch.harville.dev/v1alpha1, kind: User, name: $2, uid: 00000000-0000-0000-0000-000000000000}]
spec: {accessModes: [ReadWriteMany], storageClassName: hatch-e2e-rwx, resources: {requests: {storage: 64Mi}}}
PVC
}

# A real GitHub sign-in can't run here, so dev writes what a link leaves in the shared ~/.config/gh: gh's hosts.yml
# with a stand-in token, and the hatch.gitconfig hatch-forge writes. login-b must then have a working gh and git.
# shellcheck disable=SC2016 # the single-quoted strings are scripts for the workspace's shell
prove_forge_links() {
  client "$work/client" 'printf "github.com:\n    users:\n        octo-e2e:\n            oauth_token: gho_e2e_standin\n    git_protocol: https\n    oauth_token: gho_e2e_standin\n    user: octo-e2e\n" >~/.config/gh/hosts.yml &&
    f=~/.config/gh/hatch.gitconfig && git config --file $f credential.https://github.com.helper "" &&
    git config --file $f --add credential.https://github.com.helper "!/usr/local/bin/gh auth git-credential" &&
    git config --file $f user.name octo-e2e && git config --file $f user.email 7+octo-e2e@users.noreply.github.com'
  got=$(ssh_as "$work/client" login-b 'gh auth token --hostname github.com' 2>&1 || true)
  [ "$got" = gho_e2e_standin ] && pass "a GitHub link made in one workspace signs gh in in another" ||
    fail "login-b's gh token is '$got', want the shared stand-in"
  got=$(ssh_as "$work/client" login-b 'printf "protocol=https\nhost=github.com\n\n" | git credential fill | grep ^password=' 2>&1 || true)
  [ "$got" = password=gho_e2e_standin ] && pass "and git over HTTPS to github.com gets it from gh's credential helper" ||
    fail "login-b's git credential for github.com is '$got'"
  got=$(ssh_as "$work/client" login-b 'git config user.email' 2>&1 || true)
  [ "$got" = 7+octo-e2e@users.noreply.github.com ] && pass "and commits carry the linked account's identity" ||
    fail "login-b's commit email is '$got'"
  client "$work/client" 'rm -f ~/.config/gh/hosts.yml ~/.config/gh/hatch.gitconfig'
}

prove_logins() {
  step "prove a User's workspaces share one Claude Code login"
  set_runtime_class ''
  docker exec "$cluster-control-plane" sh -c 'mkdir -p /var/lib/hatch-e2e-login/ada && chown 1000:1000 /var/lib/hatch-e2e-login/ada'
  kubectl apply -f - >/dev/null <<PV
apiVersion: v1
kind: PersistentVolume
metadata: {name: hatch-e2e-login-ada}
spec:
  capacity: {storage: 64Mi}
  accessModes: [ReadWriteMany]
  storageClassName: hatch-e2e-rwx
  persistentVolumeReclaimPolicy: Retain
  claimRef: {namespace: $namespace, name: hatch-login-ada}
  hostPath: {path: /var/lib/hatch-e2e-login/ada, type: Directory}
PV
  kubectl -n "$namespace" patch user ada --type=merge \
    -p '{"spec":{"quota":{"workspaces":10,"cpu":"64","memory":"256Gi","storage":"1Ti"}}}' >/dev/null
  helm upgrade hatch charts/hatch -n "$namespace" --reuse-values --wait --timeout 180s \
    --set logins.enabled=true --set logins.storageClassName=hatch-e2e-rwx >/dev/null
  kubectl -n "$namespace" rollout status deploy/hatch-api --timeout=120s >/dev/null

  client "$work/client" 'mkdir -p ~/.claude && printf ada-own-login >~/.claude/.credentials.json'
  expect_mcp "update_workspace gives an existing workspace the shared login" '"name":"dev"' "$work/client" update_workspace \
    "{\"name\":\"$workspace\",\"ttl\":\"8h\"}"
  kubectl -n "$namespace" patch sandbox "$workspace" --type=merge -p '{"spec":{"operatingMode":"Suspended"}}' >/dev/null
  kubectl -n "$namespace" wait --for=delete "pod/$workspace" --timeout=120s >/dev/null
  kubectl -n "$namespace" patch sandbox "$workspace" --type=merge -p '{"spec":{"operatingMode":"Running"}}' >/dev/null
  kubectl -n "$namespace" wait --for=condition=Ready "sandbox/$workspace" --timeout=180s >/dev/null
  claim=$(kubectl -n "$namespace" get pvc hatch-login-ada -o jsonpath='{.status.phase} {.metadata.ownerReferences[0].kind}/{.metadata.ownerReferences[0].name}')
  [ "$claim" = "Bound User/ada" ] && pass "the API made hatch-login-ada, owned by User ada" || fail "hatch-login-ada is '$claim'"

  expect_mcp "a second workspace of ada's is created" '"name":"login-b"' "$work/client" create_workspace \
    "{\"name\":\"login-b\",\"image\":\"$workspace_image\",\"size\":\"small\"}"
  kubectl -n "$namespace" wait --for=condition=Ready sandbox/login-b --timeout=180s >/dev/null
  got=$(ssh_as "$work/client" login-b 'cat ~/.claude/.credentials.json' 2>&1 || true)
  [ "$got" = ada-own-login ] && pass "the existing workspace's login moved to the shared volume and reaches a new workspace" ||
    fail "the new workspace reads '$got', want the existing workspace's login"
  got=$(ssh_as "$work/client" login-b 'stat -c %u ~/.claude ~/.claude/.credentials.json' 2>&1 | tr '\n' ' ' || true)
  [ "$got" = "1000 1000 " ] && pass ".claude and the login belong to the workspace user" || fail "owners are '$got', want 1000 1000"
  ssh_as "$work/client" login-b 'printf refreshed-in-b >~/.claude/.credentials.json'
  got=$(client "$work/client" 'cat ~/.claude/.credentials.json' 2>&1 || true)
  [ "$got" = refreshed-in-b ] && pass "a login written in one workspace is read in the other" ||
    fail "the other workspace reads '$got', want refreshed-in-b"
  client "$work/client" 'printf refreshed-in-dev >~/.claude/.credentials.json'
  got=$(ssh_as "$work/client" login-b 'cat ~/.claude/.credentials.json' 2>&1 || true)
  [ "$got" = refreshed-in-dev ] && pass "and back" || fail "login-b reads '$got', want refreshed-in-dev"

  prove_forge_links

  login_pod ada | expect_admission_admits "a pod of ada's that mounts hatch-login-ada"
  login_pod other | expect_admission_refuses "another user's pod that mounts hatch-login-ada" 'hatch-login-<user>'
  {
    echo 'apiVersion: extensions.agents.x-k8s.io/v1beta1'
    echo 'kind: SandboxTemplate'
    echo 'metadata: {name: leaky-login}'
    echo 'spec:'
    kubectl -n "$namespace" get sandbox login-b -o jsonpath='{.spec}' |
      jq '{podTemplate: {spec: {containers: .podTemplate.spec.containers, volumes: [.podTemplate.spec.volumes[] | select(.name == "login")]}}}' |
      sed 's/^/  /'
  } | expect_admission_refuses "a warm pool template that mounts a login volume" 'must not use a hatch-login-<user>'
  api=system:serviceaccount:$namespace:hatch-api
  if out=$(api_claim zed zed | kubectl -n "$namespace" create --as="$api" --dry-run=server -f - 2>&1); then
    pass "admission lets the API create a User's login claim"
  else
    fail "admission lets the API create a User's login claim: $out"
  fi
  if out=$(api_claim ada other | kubectl -n "$namespace" create --as="$api" --dry-run=server -f - 2>&1); then
    fail "admission refuses the API a login claim named for another user: it was admitted"
  elif echo "$out" | grep -q 'only a user.s login volume'; then
    pass "admission refuses the API a login claim named for another user"
  else
    fail "admission refuses the API a login claim named for another user: $out"
  fi

  if out=$(kubectl -n "$namespace" annotate --as="$api" --dry-run=server --overwrite pvc hatch-login-ada \
    hatch.harville.dev/login-claude=loggedIn 2>&1); then
    pass "admission lets the API record a login on the User's claim"
  else
    fail "admission lets the API record a login on the User's claim: $out"
  fi
  if out=$(kubectl -n "$namespace" label --as="$api" --dry-run=server --overwrite pvc hatch-login-ada \
    hatch.harville.dev/owner=bob 2>&1); then
    fail "admission refuses the API a relabeled login claim: it was admitted"
  elif echo "$out" | grep -q 'only a user.s login volume'; then
    pass "admission refuses the API a relabeled login claim"
  else
    fail "admission refuses the API a relabeled login claim: $out"
  fi
  [ "$(kubectl -n "$namespace" auth can-i delete jobs --as="$api")" = yes ] &&
    pass "the API may delete the login Jobs it replaces" || fail "the API may delete the login Jobs it replaces"

  expect_mcp "ada deletes the second login workspace" '"deleted":"login-b"' "$work/client" delete_workspace \
    '{"name":"login-b","confirm":"login-b"}'
}
