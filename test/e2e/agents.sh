# shellcheck shell=sh
# Sourced by run.sh. Proves coding-agent CLIs install into a workspace's home with their official installers and
# run from a non-interactive `ssh ws cmd`, the way remote launchers start them, and that tmux outlives a session.

prove_agents() {
  step "prove agent CLIs install and run over non-interactive ssh"
  expect_ok "Claude Code installs with its official installer" client "$work/client" 'curl -fsSL https://claude.ai/install.sh | bash'
  expect_ok "Codex installs with its official installer" client "$work/client" 'curl -fsSL https://chatgpt.com/codex/install.sh | sh'
  expect_ok "OpenCode installs with its official installer" client "$work/client" 'curl -fsSL https://opencode.ai/v2/install | bash'
  for cli in claude codex opencode; do
    expect_ok "a non-interactive ssh command runs $cli --version" client "$work/client" "$cli --version"
  done
  expect_ok "a tmux session starts over ssh" client "$work/client" 'tmux new-session -d -s e2e sleep 600'
  expect_ok "the tmux session survives the ssh session that started it" client "$work/client" 'tmux has-session -t e2e'
  client "$work/client" 'tmux kill-server' >/dev/null 2>&1 || true
}
