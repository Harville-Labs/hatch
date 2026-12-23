#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

base=${CHANGELOG_BASE:-$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main 2>/dev/null || true)}
[ -n "$base" ] || exit 0
changed=$(git diff --name-only "$base" -- api cmd internal charts/hatch images web/src | grep -vE '_test\.go$|\.test\.ts$' || true)
[ -n "$changed" ] || exit 0
git diff --quiet "$base" -- CHANGELOG.md || exit 0
if git log --format=%B "$base..HEAD" | grep -qx 'Changelog: none'; then exit 0; fi
echo "CHANGELOG.md:1:1 This change touches code users run but adds nothing to CHANGELOG.md. Add a line under its heading in \`## [Unreleased]\` (Added, Changed, Fixed, Removed or Security), or, if no user will notice it, end the last commit's message with the trailer \`Changelog: none\`. Changed: $(echo "$changed" | paste -sd " " -)"
exit 1
