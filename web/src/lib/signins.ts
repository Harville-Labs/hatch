import type { SignIn } from "./api.ts";
import type { Tone } from "./format.ts";
import { harnessLabel } from "./harnesses.ts";

export type SignInStatus = { label: string; tone: Tone; detail: string };

export function signInStatus(signIn: SignIn): SignInStatus {
	const label = harnessLabel(signIn.harness);
	if (signIn.login?.state === "pending") {
		return {
			label: "signing in",
			tone: "info",
			detail: `Waiting for you to approve the ${label} sign-in.`,
		};
	}
	switch (signIn.signedIn) {
		case "yes":
			return {
				label: "signed in",
				tone: "success",
				detail: signIn.shared
					? `Your shared ${label} login signs in every workspace of yours.`
					: signIn.harness === "opencode"
						? "OpenCode has a model provider: a provider key in your credentials, or an opencode auth login."
						: `This workspace holds a ${label} login.`,
			};
		case "no":
			return {
				label: "not signed in",
				tone: signIn.login?.state === "failed" ? "danger" : "neutral",
				detail: signIn.login?.message ?? `Remote Control waits until ${label} is signed in.`,
			};
		default:
			return {
				label: "can't verify",
				tone: "neutral",
				detail: `hatch couldn't check the ${label} login in this workspace. It may still work; open the workspace over SSH to check.`,
			};
	}
}

const remoteControlStates: Record<string, { label: string; tone: Tone }> = {
	"waiting-install": { label: "not installed", tone: "neutral" },
	"waiting-login": { label: "waiting for sign-in", tone: "neutral" },
	starting: { label: "starting", tone: "info" },
	connected: { label: "connected", tone: "success" },
};

export function remoteControlStatus(state: string | undefined): { label: string; tone: Tone } {
	if (state === undefined) return { label: "no report yet", tone: "neutral" };
	return remoteControlStates[state] ?? { label: state, tone: "neutral" };
}

export function signInPending(signIns: SignIn[]): boolean {
	return signIns.some(
		(s) =>
			s.login?.state === "pending" || (s.signedIn === "yes" && s.remoteControl === "waiting-login"),
	);
}
