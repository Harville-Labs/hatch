#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if [ "${GITHUB_ACTIONS:-}" != true ]; then
  if ! command -v xfmt >/dev/null; then
    echo "error: xfmt is not installed; install the version xfmt.toml names from https://github.com/Harville-Labs/xfmt#install" >&2
    exit 1
  fi
  xfmt --check .
fi

go tool govulncheck ./...
go test ./...
(cd crew && go test ./...)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp -R charts/hatch "$tmp/hatch"
sed -i.bak 's/^version: .*/&+0123abcd/' "$tmp/hatch/Chart.yaml"
if helm template hatch "$tmp/hatch" | grep -q 'helm.sh/chart: .*+'; then
  echo "charts/hatch: a chart version with build metadata (as Flux sets when installing from Git) must not reach a label; replace '+' in hatch.labels" >&2
  exit 1
fi
scripts/release.sh chart v0.0.0 "$tmp/release" >/dev/null
scripts/release.sh crew v0.0.0 "$tmp/release"
if helm template hatch charts/hatch --set isolation.runtimeClassName= >/dev/null 2>&1; then
  echo "error: the chart rendered with an empty isolation.runtimeClassName and allowRunc false; it must refuse" >&2
  exit 1
fi
helm template hatch charts/hatch --set isolation.runtimeClassName= --set isolation.allowRunc=true >/dev/null
if helm template hatch charts/hatch --set isolation.allowRunc=true --set api.http.enabled=true >/dev/null 2>&1; then
  echo "error: the chart rendered api.http without an issuer, audience and host; it must refuse" >&2
  exit 1
fi
helm template hatch charts/hatch --set isolation.allowRunc=true --set api.http.enabled=true \
  --set api.http.issuer=https://auth.example.com/ --set api.http.audience=hatch --set api.http.ingress.host=hatch.example.com |
  grep -q '^kind: Ingress$'
if helm template hatch charts/hatch --set isolation.allowRunc=true --set api.web.enabled=true \
  --set api.web.clientSecret.name=hatch-web >/dev/null 2>&1; then
  echo "error: the chart rendered api.web without api.http; it must refuse" >&2
  exit 1
fi
if helm template hatch charts/hatch --set isolation.allowRunc=true --set api.http.enabled=true \
  --set api.http.issuer=https://auth.example.com/ --set api.http.audience=hatch --set api.http.ingress.host=hatch.example.com \
  --set api.web.enabled=true >/dev/null 2>&1; then
  echo "error: the chart rendered api.web without api.web.clientSecret.name; it must refuse" >&2
  exit 1
fi
helm template hatch charts/hatch --set isolation.allowRunc=true --set api.http.enabled=true \
  --set api.http.issuer=https://auth.example.com/ --set api.http.audience=hatch --set api.http.ingress.host=hatch.example.com \
  --set api.web.enabled=true --set api.web.clientSecret.name=hatch-web | grep -q -- '- path: /$'
with_previews() {
  helm template hatch charts/hatch --set isolation.allowRunc=true --set api.http.enabled=true \
    --set api.http.issuer=https://auth.example.com/ --set api.http.audience=hatch --set api.http.ingress.host=hatch.example.com \
    --set api.web.enabled=true --set api.web.clientSecret.name=hatch-web --set "api.web.previews.domain=$1"
}
with_previews preview.example.com | grep -q 'host: "\*.preview.example.com"'
for domain in example.com hatch.example.com preview.hatch.example.com; do
  if with_previews "$domain" >/dev/null 2>&1; then
    echo "error: the chart rendered the preview domain $domain for the app's host hatch.example.com; it must refuse" >&2
    exit 1
  fi
done
if helm template hatch charts/hatch --set isolation.allowRunc=true --set 'api.ci.rules[0].user=ada' >/dev/null 2>&1; then
  echo "error: the chart rendered api.ci.rules without api.http and api.web; it must refuse" >&2
  exit 1
fi
if helm template hatch charts/hatch --set isolation.allowRunc=true --set logins.enabled=true >/dev/null 2>&1; then
  echo "error: the chart rendered logins.enabled without a logins.storageClassName; it must refuse" >&2
  exit 1
fi
helm template hatch charts/hatch --set isolation.allowRunc=true --set logins.enabled=true --set logins.storageClassName=rwx -s templates/api-config.yaml |
  grep -q 'storageClassName: "rwx"'
if helm template hatch charts/hatch --set 'isolation.modelEndpoints[0].cidr=10.1.10.50/32' >/dev/null 2>&1; then
  echo "error: the chart rendered an isolation.modelEndpoints entry without ports; it must refuse" >&2
  exit 1
fi
helm template hatch charts/hatch -s templates/workspace-networkpolicy.yaml \
  --set 'isolation.modelEndpoints[0].cidr=10.1.10.50/32' --set 'isolation.modelEndpoints[0].ports={8000}' |
  grep -A4 'cidr: 10.1.10.50/32' | grep -q 'port: 8000'
if helm template hatch charts/hatch | grep -q 'hatch-egress\|hatch.harville.dev/egress'; then
  echo "error: the chart rendered something of the egress proxy with egress.enabled false" >&2
  exit 1
fi
helm template hatch charts/hatch --set egress.enabled=true -s templates/workspace-networkpolicy.yaml |
  grep -q 'key: hatch.harville.dev/egress, operator: NotIn, values: \[limited\]'
helm template hatch charts/hatch --set egress.enabled=true --set 'egress.ceiling={*.example.com}' -s templates/workspace-networkpolicy.yaml |
  grep -q 'key: batch.kubernetes.io/job-name, operator: Exists'
helm template hatch charts/hatch --set egress.enabled=true -s templates/egress.yaml |
  grep -A2 'name: HATCH_EGRESS_MEMORY_LIMIT' | grep -q 'resourceFieldRef: {resource: limits.memory}'
if helm template hatch charts/hatch --set egress.enabled=true --set 'egress.ceiling={*.example.com}' \
  --set images.buildRepository=registry.example.com/built --set images.pushSecret=push >/dev/null 2>&1; then
  echo "error: the chart rendered egress.ceiling with image builds, which bypass the proxy; it must refuse" >&2
  exit 1
fi
(cd web && npm ci && npm test)
uv run --locked --group docs zensical build --strict --clean
