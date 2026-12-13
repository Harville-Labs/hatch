import { describe, expect, it } from "vitest";
import type { SignIn } from "./api.ts";
import { sshSignIn } from "./harnesses.ts";
import { remoteControlStatus, signInPending, signInStatus } from "./signins.ts";

const base: SignIn = { harness: "codex", signedIn: "no", shared: false, web: true };

describe("signInStatus", () => {
	it("says it can't verify a login hatch couldn't check, never that it is connected", () => {
		const status = signInStatus({ ...base, signedIn: "unknown", remoteControl: "connected" });
		expect(status.label).toBe("can't verify");
		expect(status.detail).toContain("couldn't check");
	});

	it("shows a pending sign-in before the workspace's login state", () => {
		expect(signInStatus({ ...base, login: { state: "pending", url: "https://x" } }).label).toBe(
			"signing in",
		);
	});

	it("shows why the last sign-in failed", () => {
		const status = signInStatus({
			...base,
			login: { state: "failed", message: "the code expired; start again" },
		});
		expect(status).toMatchObject({ tone: "danger", detail: "the code expired; start again" });
	});

	it("says a shared login signs in every workspace", () => {
		expect(
			signInStatus({ ...base, harness: "claude", signedIn: "yes", shared: true }).detail,
		).toContain("every workspace");
	});
});

describe("OpenCode", () => {
	it("says a provider signs it in, not a login of its own", () => {
		expect(signInStatus({ ...base, harness: "opencode", signedIn: "yes" }).detail).toContain(
			"model provider",
		);
	});
});

describe("signInPending", () => {
	it("keeps polling until Remote Control picks up a new login", () => {
		expect(signInPending([{ ...base, signedIn: "yes", remoteControl: "waiting-login" }])).toBe(
			true,
		);
		expect(signInPending([{ ...base, signedIn: "yes", remoteControl: "connected" }])).toBe(false);
		expect(signInPending([{ ...base, signedIn: "yes", remoteControl: "starting" }])).toBe(false);
		expect(signInPending([{ ...base, signedIn: "no", remoteControl: "waiting-login" }])).toBe(
			false,
		);
	});
});

describe("remoteControlStatus", () => {
	it("names states the supervisor reports, and an absent report", () => {
		expect(remoteControlStatus("waiting-login").label).toBe("waiting for sign-in");
		expect(remoteControlStatus(undefined).label).toBe("no report yet");
	});
});

describe("sshSignIn", () => {
	it("gives each harness a command to sign in over SSH", () => {
		for (const harness of ["claude", "codex", "t3", "opencode"]) {
			expect(sshSignIn(harness, "dev").join(" ")).toContain("dev");
		}
	});
});
