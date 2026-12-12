import type { LoginState } from "./api.ts";
import type { Tone } from "./format.ts";

type Harness = { label: string; app: string };

const known: Record<string, Harness> = {
	claude: { label: "Claude", app: "the Claude app" },
	codex: { label: "Codex", app: "the ChatGPT app" },
	t3: { label: "T3 Code", app: "the T3 Code app" },
	antigravity: { label: "Antigravity", app: "the Antigravity dashboard" },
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
