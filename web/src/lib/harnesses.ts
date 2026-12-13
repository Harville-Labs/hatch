import { type LoginState, remoteControlStates } from "./api.ts";
import type { Tone } from "./format.ts";

type Harness = { label: string; app?: string; where: string; namesEachSession?: true };

const known: Record<string, Harness> = {
	claude: { label: "Claude", app: "Claude", where: "claude.ai/code and the Claude apps" },
	codex: { label: "Codex", app: "ChatGPT", where: "Codex in ChatGPT" },
	t3: { label: "T3 Code", app: "T3 Code", where: "the T3 Code app" },
	opencode: { label: "OpenCode", where: "the OpenCode app, paired over SSH" },
	antigravity: {
		label: "Antigravity",
		app: "Antigravity",
		where: "antigravity.google.com",
		namesEachSession: true,
	},
};

export function harnessLabel(name: string): string {
	return known[name]?.label ?? name;
}

export function harnessApp(name: string): string | undefined {
	return known[name]?.app;
}

export function harnessNamesEachSession(name: string): boolean {
	return known[name]?.namesEachSession === true;
}

export function harnessWhere(name: string): string {
	return known[name]?.where ?? "its app";
}

export function remoteControlChoices(offered: string[] | undefined): string[] {
	return [...new Set(offered ?? [])].filter((name) => name !== "");
}

export function remoteControlField(
	choices: string[],
	checked: Record<string, boolean>,
): string[] | undefined {
	const chosen = choices.filter((name) => checked[name]);
	return chosen.length > 0 ? chosen : undefined;
}

export const loginStatus: Record<LoginState, { label: string; tone: Tone }> = {
	none: { label: "not linked", tone: "neutral" },
	pending: { label: "waiting for code", tone: "info" },
	loggedIn: { label: "linked", tone: "success" },
	failed: { label: "failed", tone: "danger" },
};

export function signInUrl(url: string | undefined): string | undefined {
	if (url === undefined || !URL.canParse(url)) return undefined;
	return new URL(url).protocol === "https:" ? url : undefined;
}

export type RemoteControlState = (typeof remoteControlStates)[number];

export function isRemoteControlState(state: string | undefined): state is RemoteControlState {
	return remoteControlStates.some((known) => known === state);
}

export const remoteControlStatus: Record<RemoteControlState, { label: string; tone: Tone }> = {
	installing: { label: "installing", tone: "info" },
	"install-failed": { label: "install failed", tone: "danger" },
	"waiting-login": { label: "needs sign-in", tone: "neutral" },
	starting: { label: "starting", tone: "info" },
	connected: { label: "connected", tone: "success" },
	failed: { label: "failed", tone: "danger" },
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
		const shown = isRemoteControlState(state)
			? remoteControlStatus[state]
			: { label: state, tone: "neutral" as const };
		return { ...entry, status: { state, ...shown } };
	});
}

export function sshSignIn(harness: string, alias: string): string[] {
	switch (harness) {
		case "claude":
			return [`\`ssh ${alias}\`, run \`claude\`, and sign in with \`/login\`.`];
		case "codex":
			return [`\`ssh -t ${alias} codex login --device-auth\`, then enter the code it prints.`];
		case "t3":
			return [
				`\`ssh -t ${alias} t3 up --connect --yes --headless\`, then approve the code it prints.`,
			];
		case "opencode":
			return [
				`\`ssh -t ${alias} opencode auth login\` signs in to a model provider. A provider key under Credentials, such as \`ANTHROPIC_API_KEY\`, counts too.`,
				`Pair each phone or browser once: \`ssh ${alias} 'opencode pair --remote --yes'\` prints a one-time link to open in the OpenCode app.`,
			];
		case "antigravity":
			return [
				`\`ssh -t ${alias} agy login --no-browser\`, open the Google link it prints, and paste the code back.`,
			];
		default:
			return [];
	}
}

export function signInNote(harness: string, shared: LoginState | undefined): string {
	switch (harness) {
		case "claude":
			if (shared === "loggedIn") return "Uses your linked Claude login.";
			if (shared !== undefined) return "Uses the Claude login you link once for every workspace.";
			return "Signs in once in the workspace, from its page.";
		case "codex":
			return "Signs in once in each workspace, from its page. OpenAI doesn't allow sharing a Codex login.";
		case "t3":
			return "Approves a T3 code once in each workspace. It drives Claude or Codex, so sign in to one of them too.";
		case "opencode":
			return "Signs in over SSH, or uses a provider key under Credentials.";
		case "antigravity":
			return "Signs in with Google once in each workspace, from its page.";
		default:
			return "Signs in once in the workspace.";
	}
}
