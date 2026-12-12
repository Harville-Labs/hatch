#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

usage() {
  echo "usage: scripts/release.sh notes <tag> | chart <tag> <dir>, with <tag> like v0.1.0" >&2
  exit 2
}

[ $# -ge 2 ] || usage
command=$1
tag=$2
if ! printf '%s\n' "$tag" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'; then
  echo "error: $tag is not a release tag; tag releases v<major>.<minor>.<patch>, like v0.1.0" >&2
  exit 1
fi
version=${tag#v}

notes() {
  section=$(awk -v version="$version" '
    /^## / { if (found) exit; found = index($0, "## [" version "]") == 1; next }
    /^\[[^]]+\]: / { if (found) exit }
    found { print }
  ' CHANGELOG.md 2>/dev/null || true)
  if [ -z "$(printf '%s' "$section" | tr -d '[:space:]')" ]; then
    echo "error: CHANGELOG.md has no notes under \`## [$version]\`; rename \`## [Unreleased]\` to \`## [$version] - <date>\` in a PR before tagging $tag" >&2
    exit 1
  fi
  printf '%s\n' "$section" | sed -e '/./,$!d'
}

chart() {
  out=$3
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  cp -R charts/hatch "$work/hatch"
  template="$work/hatch/files/workspace.yaml"
  for image in ghcr.io/harville-labs/hatch/workspace ghcr.io/harville-labs/hatch/desktop ghcr.io/harville-labs/hatch/docker; do
    if [ "$(grep -c "image: $image:latest\$" "$template")" -ne 1 ]; then
      echo "error: charts/hatch/files/workspace.yaml must name $image:latest exactly once so a release can pin it" >&2
      exit 1
    fi
    sed "s|image: $image:latest\$|image: $image:$tag|" "$template" >"$template.new"
    mv "$template.new" "$template"
  done
  mkdir -p "$out"
  helm package "$work/hatch" --version "$version" --app-version "$tag" --destination "$out" >/dev/null
  package="$out/hatch-$version.tgz"

  rendered=$(helm template hatch "$package" --set isolation.allowRunc=true --set idler.enabled=true)
  unpinned=$(printf '%s\n' "$rendered" | grep -oE 'ghcr\.io/harville-labs/hatch/[a-z]+:[^" ]+' | sort -u | grep -v ":$tag\$" || true)
  if [ -n "$unpinned" ]; then
    echo "error: the packaged chart still names hatch images not pinned to $tag:" >&2
    echo "$unpinned" >&2
    exit 1
  fi
  echo "$package"
}

case $command in
  (notes) [ $# -eq 2 ] || usage; notes ;;
  (chart) [ $# -eq 3 ] || usage; chart "$@" ;;
  (*) usage ;;
esac
