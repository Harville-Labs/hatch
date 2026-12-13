import type { LoginState } from "./api.ts";
import { codexRemoteControlSteps } from "./connect.ts";
import type { Tone } from "./format.ts";

type Harness = { label: string; app: string };

const known: Record<string, Harness> = {
	claude: { label: "Claude", app: "the Claude app" },
	codex: { label: "Codex", app: "the ChatGPT app" },
	t3: { label: "T3 Code", app: "the T3 Code app" },
	opencode: { label: "OpenCode", app: "the OpenCode app" },
};

export function harnessLabel(name: string): string {
	return known[name]?.label ?? name;
}

export function remoteControlChoices(offered: string[] | undefined): string[] {
	return [...new Set(offered ?? [])].filter((name) => name !== "");
}

export function remoteControlHint(choices: string[]): string {
	const apps = [...new Set(choices.flatMap((name) => known[name]?.app ?? []))];
	const from = apps.length > 0 ? apps.join(" or ") : "its app";
	return `Runs the agent's Remote Control in the workspace, so you can drive it from ${from}.`;
}

export function remoteControlField(
	choices: string[],
	checked: Record<string, boolean>,
): string[] | undefined {
	const chosen = choices.filter((name) => checked[name]);
	return chosen.length > 0 ? chosen : undefined;
}

export const loginStatus: Record<LoginState, { label: string; tone: Tone }> = {
	none: { label: "signed out", tone: "neutral" },
	pending: { label: "waiting for code", tone: "info" },
	loggedIn: { label: "signed in", tone: "success" },
	failed: { label: "failed", tone: "danger" },
};

export function signInUrl(url: string | undefined): string | undefined {
	if (url === undefined || !URL.canParse(url)) return undefined;
	return new URL(url).protocol === "https:" ? url : undefined;
}

const remoteStates: Record<string, { label: string; tone: Tone }> = {
	"waiting-install": { label: "waiting for install", tone: "neutral" },
	"waiting-login": { label: "waiting for login", tone: "neutral" },
	starting: { label: "starting", tone: "info" },
	connected: { label: "connected", tone: "success" },
};

export type RemoteControlEntry = {
	harness: string;
	label: string;
	status?: { state: string; label: string; tone: Tone };
};

export function remoteControlEntries(
	remoteControl: string[] | undefined,
	status: Record<string, string> | undefined,
): RemoteControlEntry[] {
	return remoteControlChoices(remoteControl).map((harness) => {
		const state = status?.[harness];
		const entry: RemoteControlEntry = { harness, label: harnessLabel(harness) };
		if (state === undefined) return entry;
		return {
			...entry,
			status: { state, ...(remoteStates[state] ?? { label: state, tone: "neutral" }) },
		};
	});
}

export type RemoteControlNotice = {
	title: string;
	awake: string;
	next: string[];
	login: string;
};

function nextSteps(harness: string, alias: string, shared: boolean): string[] {
	switch (harness) {
		case "claude":
			return shared
				? [
						"Sign in to Claude once under Logins. Every workspace of yours with Claude Remote Control uses that login.",
					]
				: [`\`ssh ${alias}\`, run \`claude\`, and sign in with \`/login\`.`];
		case "codex":
			return codexRemoteControlSteps(alias);
		case "t3":
			return [
				`Install T3 Code: \`ssh ${alias} 'curl -fsSL https://t3.codes/install.sh | sh'\`.`,
				`Sign in to T3 Connect: \`ssh -t ${alias} t3 up --connect --yes --headless\`, then approve the code it prints at accounts.t3.codes/device. Ignore the service error it ends with.`,
				"T3 Code drives Claude Code or Codex, so install and sign in to one of them in the workspace too.",
			];
		case "opencode":
			return [
				`Install the v2 CLI: \`ssh ${alias} 'curl -fsSL https://opencode.ai/v2/install | bash'\`, and set up a model provider.`,
				`Pair each phone or browser once: \`ssh ${alias} '~/.opencode/bin/opencode pair --remote --yes'\` prints a one-time link to open in the OpenCode app.`,
			];
		default:
			return [];
	}
}

export function remoteControlNotice(
	harness: string,
	alias: string,
	shared: boolean,
): RemoteControlNotice {
	return {
		title: `Turn on ${harnessLabel(harness)} Remote Control?`,
		awake:
			"The workspace stays awake: hatch never puts it to sleep for being idle while Remote Control is on. Its stop-after time and Sleep still stop it.",
		next: nextSteps(harness, alias, shared),
		login: shared
			? "Its login is shared: the one under Logins serves all your workspaces."
			: "Its login stays in this workspace. Each other workspace signs in on its own.",
	};
}
