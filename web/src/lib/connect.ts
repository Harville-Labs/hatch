export type Harness = {
  name: string;
  steps: string[];
  docs: string;
};

const docsBase = "https://harville-labs.github.io/hatch/use";

export const sshConfigHint =
  "Add this to ~/.ssh/config on your computer. Set IdentityFile to the private key whose public half is registered with hatch. Keep IdentitiesOnly yes: a client that offers several keys can't wake a sleeping workspace.";

export function harnesses(alias: string): Harness[] {
  return [
    {
      name: "Claude",
      steps: [
        `Claude app: New environment, SSH, Add SSH connection, host \`${alias}\`. Load the key in ssh-agent first; the app can't prompt for a passphrase.`,
        `Claude Code CLI: \`ssh ${alias}\`, then run \`claude\`. Not installed yet? \`curl -fsSL https://claude.ai/install.sh | bash\`.`,
        "Pick `/home/hatch` or a folder under it, so your work survives a sleep.",
      ],
      docs: `${docsBase}/harnesses/claude-code/`,
    },
    {
      name: "Codex",
      steps: [
        `ChatGPT app: once the Codex CLI in the workspace is signed in, turn on the \`${alias}\` host under Settings, Connections.`,
        `Codex CLI: \`ssh ${alias}\`, then run \`codex\`. Not installed yet? \`curl -fsSL https://chatgpt.com/codex/install.sh | sh\`.`,
        "Pick `/home/hatch` or a folder under it as the project folder.",
      ],
      docs: `${docsBase}/harnesses/codex-app/`,
    },
    {
      name: "Cursor (Grok Build)",
      steps: [
        `Remote-SSH reads \`~/.ssh/config\`: connect to the host \`${alias}\`.`,
        "Open `/home/hatch` or a folder under it. Add `ServerAliveInterval` to the entry so an idle connection isn't dropped.",
      ],
      docs: `${docsBase}/harnesses/grok-build/`,
    },
  ];
}

export const remoteControlInstalls =
  "Turning on Remote Control installs the Claude or Codex CLI in the workspace for you.";

export const agentPrompt = "Connect this computer to my hatch workspaces";

export type Segment = { text: string; code: boolean };

export function segments(step: string): Segment[] {
  return step
    .split("`")
    .map((text, i) => ({ text, code: i % 2 === 1 }))
    .filter((segment) => segment.text !== "");
}
