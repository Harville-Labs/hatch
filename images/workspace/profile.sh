#!/bin/sh
case ":$PATH:" in
*":$HOME/.local/bin:"*) ;;
*) PATH="$HOME/.local/bin:$HOME/.opencode/bin:$HOME/go/bin:$HOME/.cargo/bin:$HOME/.bun/bin:$HOME/.local/share/pnpm/bin:$PATH" ;;
esac
export PATH
export LANG="${LANG:-C.UTF-8}"
for hatch_env in /etc/hatch/env/*; do
  [ -f "$hatch_env" ] || continue
  case ${hatch_env##*/} in
  [!A-Za-z_]* | *[!A-Za-z0-9_]* | HATCH_OPENCODE_CONFIG) ;;
  *) export "${hatch_env##*/}=$(cat "$hatch_env")" ;;
  esac
done
hatch_env=/etc/hatch/env/HATCH_OPENCODE_CONFIG
if [ "${OPENCODE_CONFIG:-$hatch_env}" = "$hatch_env" ]; then
  if [ -f "$hatch_env" ]; then export OPENCODE_CONFIG="$hatch_env"; else unset OPENCODE_CONFIG; fi
fi
unset hatch_env
