# Login shells source this from /etc/profile.d. For `ssh ws cmd`, sshd runs a non-login bash that reads neither
# /etc/profile nor /etc/environment (UsePAM is off) but does read /etc/bash.bashrc, which sources this first.
case ":$PATH:" in
  *":$HOME/.local/bin:"*) ;;
  *) PATH="$HOME/.local/bin:$HOME/.opencode/bin:$PATH" ;;
esac
export PATH
export LANG="${LANG:-C.UTF-8}"
