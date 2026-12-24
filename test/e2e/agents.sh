installs_within_three_tries() {
  expect_ok "$1" client "$work/client" "set -o pipefail; for try in 1 2 3; do ($2) && exit 0; echo \"try \$try failed\" >&2; sleep 10; done; exit 1"
}

prove_agents() {
  step "prove agent CLIs run over non-interactive ssh, from the image and from their installers"
  for cli in codex opencode; do
    expect_ok "a new workspace runs the image's $cli" client "$work/client" "test \$(command -v $cli) = /usr/local/bin/$cli && $cli --version"
  done
  installs_within_three_tries "Claude Code installs with its official installer" 'curl -fsSL https://claude.ai/install.sh | bash'
  installs_within_three_tries "Codex installs with its official installer" 'curl -fsSL https://chatgpt.com/codex/install.sh | sh'
  installs_within_three_tries "OpenCode installs with its official installer" 'curl -fsSL https://opencode.ai/v2/install | bash'
  for cli in claude codex opencode; do
    expect_ok "a non-interactive ssh command runs the $cli installed in the home directory" client "$work/client" \
      "case \$(command -v $cli) in \$HOME/*) $cli --version ;; *) exit 1 ;; esac"
  done
  expect_ok "a tmux session starts over ssh" client "$work/client" 'tmux new-session -d -s e2e sleep 600'
  expect_ok "the tmux session survives the ssh session that started it" client "$work/client" 'tmux has-session -t e2e'
  client "$work/client" 'tmux kill-server' >/dev/null 2>&1 || true
}
