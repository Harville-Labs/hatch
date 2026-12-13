#!/bin/sh
# /opt/hatch/cli/bin/<cli> runs this. Its PATH entry comes after the home directory's, so a CLI the user installed
# wins. Claude's own updater installs into ~/.local, so it runs from the image. Codex, t3 and OpenCode update only a
# copy in their own home layout, so the first run copies the image's into that layout, as their installers lay it out.
set -eu

cli=${0##*/}
image=/opt/hatch/cli/$cli
version=$(cat "$image/VERSION")

seed() {
  case $cli in
    codex)
      root=$HOME/.codex/packages/standalone
      release=$root/releases/$version-$(jq -r .target "$image/codex-package.json")
      mkdir -p "$root/releases" "$HOME/.local/bin"
      if [ ! -x "$release/bin/codex" ]; then
        rm -rf "$release.hatch"
        cp -a "$image" "$release.hatch" || { rm -rf "$release.hatch"; return 1; }
        rm -rf "$release" && mv "$release.hatch" "$release" || return 1
      fi
      ln -sfn "$release" "$root/current" && ln -sfn "$root/current/bin/codex" "$HOME/.local/bin/codex"
      ;;
    t3)
      release=$HOME/.t3/runtime/versions/$version
      mkdir -p "$HOME/.t3/runtime/versions" "$HOME/.local/bin"
      if [ "$(cat "$release/.install-complete" 2>/dev/null)" != "$version" ]; then
        rm -rf "$release.hatch"
        { cp -a "$image" "$release.hatch" && echo "$version" >"$release.hatch/.install-complete"; } || { rm -rf "$release.hatch"; return 1; }
        rm -rf "$release" && mv "$release.hatch" "$release" || return 1
      fi
      printf "#!/bin/sh\nexec '%s' \"\$@\"\n" "$release/t3" >"$HOME/.local/bin/t3.hatch" &&
        chmod 0755 "$HOME/.local/bin/t3.hatch" && mv "$HOME/.local/bin/t3.hatch" "$HOME/.local/bin/t3"
      ;;
    opencode)
      mkdir -p "$HOME/.opencode/bin"
      cp "$image/opencode" "$HOME/.opencode/bin/opencode.hatch" || { rm -f "$HOME/.opencode/bin/opencode.hatch"; return 1; }
      mv "$HOME/.opencode/bin/opencode.hatch" "$HOME/.opencode/bin/opencode"
      ;;
  esac
}

case $cli in
  claude) exec "$image/claude" "$@" ;;
  codex) home=$HOME/.local/bin/codex baked=$image/bin/codex ;;
  t3) home=$HOME/.local/bin/t3 baked=$image/t3 ;;
  opencode) home=$HOME/.opencode/bin/opencode baked=$image/opencode ;;
  *) echo "hatch-cli: no agent CLI named $cli" >&2; exit 2 ;;
esac
[ -x "$home" ] && exec "$home" "$@"
state=$HOME/.local/state/hatch
mkdir -p "$state"
if (flock 9 && { [ -x "$home" ] || seed; }) 9>"$state/seed-$cli.lock" 2>>"$state/seed-$cli.log" && [ -x "$home" ]; then
  exec "$home" "$@"
fi
echo "hatch-cli: could not copy $cli into the home directory (see $state/seed-$cli.log); running the image's copy, which can't update itself" >&2
exec "$baked" "$@"
