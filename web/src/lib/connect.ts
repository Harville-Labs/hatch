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
				`Claude Code CLI: \`ssh ${alias}\`, install it with \`curl -fsSL https://claude.ai/install.sh | bash\`, then run \`claude\`.`,
				`Claude app: New environment, SSH, Add SSH connection, host \`${alias}\`. Load the key in ssh-agent first; the app can't prompt for a passphrase.`,
				"Pick `/home/hatch` or a folder under it, so your work survives a sleep.",
			],
			docs: `${docsBase}/harnesses/claude-code/`,
		},
		{
			name: "Codex",
			steps: [
				`Codex CLI: \`ssh ${alias}\`, install it with \`curl -fsSL https://chatgpt.com/codex/install.sh | sh\`, then run \`codex\`.`,
				`ChatGPT app: install and sign in to the Codex CLI in the workspace first, then turn on the \`${alias}\` host under Settings, Connections.`,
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

export function codexRemoteControlSteps(alias: string): string[] {
	return [
		`\`ssh ${alias}\`. Codex signs in per workspace, so do this in each one.`,
		"Run `codex login --device-auth` and enter the code it prints in a browser. Turn on device code login in your ChatGPT security settings first.",
		"Within 30 seconds hatch starts `codex remote-control`. Answer its first-run questions once in `tmux attach -t remote-control-codex`, then detach with `Ctrl-b d`.",
	];
}

export type Segment = { text: string; code: boolean };

export function segments(step: string): Segment[] {
	return step
		.split("`")
		.map((text, i) => ({ text, code: i % 2 === 1 }))
		.filter((segment) => segment.text !== "");
}
