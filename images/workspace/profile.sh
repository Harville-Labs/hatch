# shellcheck shell=sh
# Login shells source this from /etc/profile.d. For `ssh ws cmd`, sshd runs a non-login bash that reads neither
# /etc/profile nor /etc/environment (UsePAM is off) but does read /etc/bash.bashrc, which sources this first.
case ":$PATH:" in
  *":$HOME/.local/bin:"*) ;;
  *) PATH="$HOME/.local/bin:$HOME/.opencode/bin:$PATH" ;;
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
# The model servers from the Account page. OpenCode merges this file into its own config; their keys are the
# HATCH_MODEL_*_KEY variables above. An OPENCODE_CONFIG the owner set elsewhere wins.
hatch_env=/etc/hatch/env/HATCH_OPENCODE_CONFIG
if [ "${OPENCODE_CONFIG:-$hatch_env}" = "$hatch_env" ]; then
  if [ -f "$hatch_env" ]; then export OPENCODE_CONFIG="$hatch_env"; else unset OPENCODE_CONFIG; fi
fi
unset hatch_env
