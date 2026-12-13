# shellcheck shell=sh disable=SC2154 # run.sh sets the variables this file reads, then sources it
# Sourced by run.sh. Proves coding-agent CLIs install into a workspace's home with their official installers and
# run from a non-interactive `ssh ws cmd`, the way remote launchers start them, and that tmux outlives a session.

installs_within_three_tries() {
  expect_ok "$1" client "$work/client" "set -o pipefail; for try in 1 2 3; do ($2) && exit 0; echo \"try \$try failed\" >&2; sleep 10; done; exit 1"
}

prove_agents() {
  step "prove agent CLIs install and run over non-interactive ssh"
  installs_within_three_tries "Claude Code installs with its official installer" 'curl -fsSL https://claude.ai/install.sh | bash'
  installs_within_three_tries "Codex installs with its official installer" 'curl -fsSL https://chatgpt.com/codex/install.sh | sh'
  installs_within_three_tries "OpenCode installs with its official installer" 'curl -fsSL https://opencode.ai/v2/install | bash'
  for cli in claude codex opencode; do
    expect_ok "a non-interactive ssh command runs $cli --version" client "$work/client" "$cli --version"
  done
  expect_ok "a tmux session starts over ssh" client "$work/client" 'tmux new-session -d -s e2e sleep 600'
  expect_ok "the tmux session survives the ssh session that started it" client "$work/client" 'tmux has-session -t e2e'
  client "$work/client" 'tmux kill-server' >/dev/null 2>&1 || true
}
