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

long=$(git ls-files -z '*.svelte' | xargs -0 wc -l | awk '$2 != "total" && $1 > 500')
if [ -n "$long" ]; then
  echo "error: split these components by responsibility; each has over 500 lines, and xfmt counts only their scripts:" >&2
  echo "$long" >&2
  exit 1
fi

scripts/check-changelog.sh

unpinned=$(grep -nE '^[[:space:]-]*uses:' .github/workflows/*.yml | grep -vE 'uses: [^@[:space:]]+@[0-9a-f]{40} +# v[0-9]+\.[0-9]+\.[0-9]+$' || true)
if [ -n "$unpinned" ]; then
  echo "error: pin each action by its full commit SHA with the release as a comment, like \`uses: actions/checkout@<40-hex sha>  # v4.4.0\`:" >&2
  echo "$unpinned" >&2
  exit 1
fi

unpinned_images=$(awk '
  FNR == 1 { delete stages }
  toupper($1) == "FROM" {
    i = 2; while ($i ~ /^--/) i++
    ref = $i
    if (toupper($(i + 1)) == "AS") stages[$(i + 2)] = 1
  }
  toupper($1) == "COPY" { ref = ""; for (i = 2; i <= NF; i++) if ($i ~ /^--from=/) ref = substr($i, 8) }
  (toupper($1) == "FROM" || toupper($1) == "COPY") && ref != "" {
    stage = ref; sub(/\$\{[^}]*\}.*/, "", stage)
    known = (ref == "scratch" || ref in stages)
    for (s in stages) if (stage != ref && index(s, stage) == 1) known = 1
    if (!known && ref !~ /^[^@]+:[^@]+@sha256:[0-9a-f]{64}$/) print FILENAME ":" FNR ": " ref
    ref = ""
  }' images/*/Dockerfile)
if [ -n "$unpinned_images" ]; then
  echo "error: pin each base image by tag and digest, like \`debian:trixie-slim@sha256:<64 hex>\`, so Renovate can bump both:" >&2
  echo "$unpinned_images" >&2
  exit 1
fi

unexplained=$(git grep -nE '^[[:space:]]*#[[:space:]]*shellcheck[[:space:]]+disable=' -- '*.sh' | grep -vE ':[[:space:]]*# shellcheck disable=SC[0-9]+(,SC[0-9]+)* # [^[:space:]]' || true)
if [ -n "$unexplained" ]; then
  echo "error: give each shellcheck suppression its reason on the same line, like \`# shellcheck disable=SC2086 # \$ssh_opts is a word list\`:" >&2
  echo "$unexplained" >&2
  exit 1
fi

generated=$(mktemp -d)
trap 'rm -rf "$generated"' EXIT
scripts/generate.sh "$generated"
if ! diff -r charts/hatch/crds "$generated" >&2; then
  echo "error: charts/hatch/crds is out of date with api/; run \`scripts/generate.sh\`" >&2
  exit 1
fi

go vet ./...
go tool -modfile=tools/golangci-lint/go.mod golangci-lint run ./...
git ls-files -z '*.sh' | xargs -0 awk 'FNR == 1 && /^#!/ { print FILENAME }' | xargs uv run --locked --group lint shellcheck -x -a
go tool govulncheck ./...
go test ./...
(cd crew && go vet ./... && go tool -modfile=../tools/golangci-lint/go.mod golangci-lint run ./... && go test ./...)
helm lint --strict charts/hatch
scripts/check-rbac.sh
git_chart=$(mktemp -d)
cp -R charts/hatch "$git_chart/hatch"
sed -i.bak 's/^version: .*/&+0123abcd/' "$git_chart/hatch/Chart.yaml"
if helm template hatch "$git_chart/hatch" | grep -q 'helm.sh/chart: .*+'; then
  echo "charts/hatch: a chart version with build metadata (as Flux sets when installing from Git) must not reach a label; replace '+' in hatch.labels" >&2
  exit 1
fi
rm -rf "$git_chart"
scripts/release.sh chart v0.0.0 "$generated/release" >/dev/null
scripts/release.sh crew v0.0.0 "$generated/release"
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
stale=$(for source in docs/assets/diagrams/*.excalidraw; do
  grep -qF "hatch-diagram-source: $(git hash-object "$source")" "${source%.excalidraw}.svg" 2>/dev/null || echo "$source"
done)
if [ -n "$stale" ]; then
  echo "error: these diagrams changed since their .svg was rendered; run \`scripts/diagrams.sh\`:" >&2
  echo "$stale" >&2
  exit 1
fi
(cd web && npm ci && npm run check)
uv run --locked --group docs zensical build --strict --clean
