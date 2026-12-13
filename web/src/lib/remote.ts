import type { SignIn, WorkspaceState } from "./api.ts";
import { harnessApp, harnessLabel, isRemoteControlState, signInUrl } from "./harnesses.ts";

export const progressSteps = [
	{ id: "install", label: "Installed", meta: "in the image" },
	{ id: "start", label: "Workspace running" },
	{ id: "signin", label: "Signed in" },
	{ id: "connect", label: "Connected" },
];

export type Progress =
	{ kind: "asleep" } | { kind: "steps"; current: number; failed: boolean; summary: string };

export function progress(
	harness: string,
	workspace: WorkspaceState,
	state: string | undefined,
): Progress {
	if (workspace === "suspended" || workspace === "expired") return { kind: "asleep" };
	const label = harnessLabel(harness);
	if (!isRemoteControlState(state)) {
		return {
			kind: "steps",
			current: 1,
			failed: false,
			summary: "Waiting for the workspace to start.",
		};
	}
	switch (state) {
		case "waiting-login":
			return {
				kind: "steps",
				current: 2,
				failed: false,
				summary: `Sign in to ${label} to connect.`,
			};
		case "starting":
			return {
				kind: "steps",
				current: 3,
				failed: false,
				summary: `Signed in. ${label} is connecting.`,
			};
		case "connected":
			return { kind: "steps", current: 4, failed: false, summary: "Connected." };
		case "failed":
			return {
				kind: "steps",
				current: 3,
				failed: true,
				summary: `${label} Remote Control keeps stopping before it connects.`,
			};
	}
}

export type SignInDestination = "account" | "workspace" | "ssh";

export function signInDestination(signIn: Pick<SignIn, "shared" | "web">): SignInDestination {
	if (signIn.shared) return "account";
	return signIn.web ? "workspace" : "ssh";
}

export type OpenLink = { href: string; label: string; lookFor: string };

export function openLink(
	signIn: Pick<
		SignIn,
		"harness" | "remoteControl" | "remoteControlUrl" | "remoteControlName" | "app"
	>,
	workspace: string,
): OpenLink | null {
	if (signIn.remoteControl !== "connected") return null;
	const href = signInUrl(signIn.remoteControlUrl) ?? signInUrl(signIn.app);
	const app = harnessApp(signIn.harness);
	if (href === undefined || app === undefined) return null;
	return {
		href,
		label: app === "Claude" ? "Open in Claude" : `Open ${app}`,
		lookFor: signIn.remoteControlName ?? workspace,
	};
}
