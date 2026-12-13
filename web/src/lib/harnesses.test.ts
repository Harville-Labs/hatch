import { describe, expect, test } from "vitest";
import { loginStates } from "./api.ts";
import {
	harnessLabel,
	loginStatus,
	remoteControlChoices,
	remoteControlEntries,
	remoteControlField,
	remoteControlHint,
	remoteControlNotice,
	signInUrl,
} from "./harnesses.ts";

describe("remote control choices", () => {
	test("a server that offers no remote control shows no choices", () => {
		expect(remoteControlChoices(undefined)).toEqual([]);
		expect(remoteControlChoices([])).toEqual([]);
	});

	test("only the harnesses the server lists are offered, in its order, once each", () => {
		expect(remoteControlChoices(["codex", "claude", "codex", ""])).toEqual(["codex", "claude"]);
		expect(remoteControlChoices(["claude"])).toEqual(["claude"]);
	});

	test("the hint names only the apps of the harnesses offered", () => {
		expect(remoteControlHint(["claude"])).toContain("the Claude app.");
		expect(remoteControlHint(["claude"])).not.toContain("ChatGPT");
		expect(remoteControlHint(["claude", "codex"])).toContain("the Claude app or the ChatGPT app.");
		expect(harnessLabel("t3")).toBe("T3 Code");
		expect(remoteControlHint(["t3", "opencode"])).toContain("the T3 Code app or the OpenCode app.");
	});

	test("an unknown harness keeps its own name and a generic hint", () => {
		expect(harnessLabel("gemini")).toBe("gemini");
		expect(remoteControlHint(["gemini"])).toContain("its app.");
	});
});

describe("remote control field in the create body", () => {
	test("nothing checked leaves the field out, so a backend without it accepts the body", () => {
		expect(remoteControlField(["claude", "codex"], {})).toBeUndefined();
		expect(remoteControlField(["claude"], { claude: false })).toBeUndefined();
	});

	test("checked harnesses are sent in the order offered", () => {
		expect(remoteControlField(["claude", "codex"], { codex: true, claude: true })).toEqual([
			"claude",
			"codex",
		]);
	});

	test("a checked harness the server no longer offers is not sent", () => {
		expect(remoteControlField(["claude"], { claude: true, codex: true })).toEqual(["claude"]);
	});
});

describe("login status", () => {
	test("every login state has a label and a tone", () => {
		for (const state of loginStates) {
			expect(loginStatus[state].label).not.toBe("");
		}
	});

	test("signed in is a success and a failed login is a danger", () => {
		expect(loginStatus.loggedIn.tone).toBe("success");
		expect(loginStatus.failed.tone).toBe("danger");
		expect(loginStatus.none.label).toBe("signed out");
	});
});

describe("sign-in links", () => {
	test("an https link is kept as is", () => {
		const url = "https://claude.ai/oauth/authorize?code=true&state=abc";
		expect(signInUrl(url)).toBe(url);
	});

	test("a missing, malformed or non-https link is not offered", () => {
		for (const url of [undefined, "", "not a url", "javascript:alert(1)", "http://claude.ai/"]) {
			expect(signInUrl(url)).toBeUndefined();
		}
	});
});

describe("remote control on a workspace row", () => {
	test("a workspace without remote control shows nothing", () => {
		expect(remoteControlEntries(undefined, undefined)).toEqual([]);
	});

	test("each harness is listed, with no status when the API reports none", () => {
		expect(remoteControlEntries(["claude", "codex"], undefined)).toEqual([
			{ harness: "claude", label: "Claude" },
			{ harness: "codex", label: "Codex" },
		]);
	});

	test("a reported status gets its label and the state badge tone", () => {
		const [claude, codex] = remoteControlEntries(["claude", "codex"], {
			claude: "connected",
			codex: "waiting-login",
		});
		expect(claude?.status).toEqual({ state: "connected", label: "connected", tone: "success" });
		expect(codex?.status).toEqual({
			state: "waiting-login",
			label: "waiting for login",
			tone: "neutral",
		});
	});

	test("a state this page doesn't know is shown as the API names it", () => {
		const [claude] = remoteControlEntries(["claude"], { claude: "paused" });
		expect(claude?.status).toEqual({ state: "paused", label: "paused", tone: "neutral" });
	});
});

describe("remote control confirmation", () => {
	test("every harness says the workspace stays awake", () => {
		for (const harness of ["claude", "codex", "t3", "opencode"]) {
			const notice = remoteControlNotice(harness, "dev", false);
			expect(notice.title).toBe(`Turn on ${harnessLabel(harness)} Remote Control?`);
			expect(notice.awake).toContain("The workspace stays awake");
			expect(notice.awake).toContain("never puts it to sleep for being idle");
		}
	});

	test("T3 Code needs a T3 Connect sign-in in the workspace", () => {
		expect(remoteControlNotice("t3", "dev", false).next.join(" ")).toContain(
			"`ssh -t dev t3 up --connect --yes --headless`",
		);
	});

	test("OpenCode pairs each device once", () => {
		expect(remoteControlNotice("opencode", "dev", false).next.join(" ")).toContain(
			"Pair each phone or browser once",
		);
	});

	test("a harness without a shared login keeps its login in the workspace", () => {
		for (const harness of ["codex", "t3", "opencode"]) {
			expect(remoteControlNotice(harness, "dev", false).login).toContain("stays in this workspace");
		}
	});

	test("a shared Claude login points at Logins instead of the workspace", () => {
		const shared = remoteControlNotice("claude", "dev", true);
		expect(shared.login).toContain("shared");
		expect(shared.next.join(" ")).toContain("Sign in tab or under Logins");
		expect(remoteControlNotice("claude", "dev", false).next.join(" ")).toContain("`/login`");
	});

	test("a harness hatch signs in from the web points at the Sign in tab and still gives the SSH way", () => {
		for (const harness of ["claude", "codex", "t3"]) {
			const next = remoteControlNotice(harness, "dev", false).next.join(" ");
			expect(next).toContain("sign in from the workspace's Sign in tab");
			expect(next).toContain("`ssh");
		}
	});

	test("an unknown harness still warns but lists no steps", () => {
		expect(remoteControlNotice("gemini", "dev", false).next).toEqual([]);
	});
});
