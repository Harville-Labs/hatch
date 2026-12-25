import { describe, expect, test } from "vitest";
import { loginStates } from "./api.ts";
import {
  harnessLabel,
  loginStatus,
  remoteControlChoices,
  remoteControlEntries,
  remoteControlField,
  signInNote,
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

  test("an unknown harness keeps its own name", () => {
    expect(harnessLabel("t3")).toBe("T3 Code");
    expect(harnessLabel("gemini")).toBe("gemini");
  });
});

describe("remote control field in the create body", () => {
  test("no pick leaves the field out, so a backend without it accepts the body", () => {
    expect(remoteControlField(["claude", "codex"], "")).toBeUndefined();
  });

  test("the one picked harness is sent alone", () => {
    expect(remoteControlField(["claude", "codex"], "codex")).toEqual(["codex"]);
  });

  test("a pick the server no longer offers is not sent", () => {
    expect(remoteControlField(["claude"], "codex")).toBeUndefined();
  });
});

describe("login status", () => {
  test("every login state has a label and a tone", () => {
    for (const state of loginStates) {
      expect(loginStatus[state].label).not.toBe("");
    }
  });

  test("linked is a success and a failed login is a danger", () => {
    expect(loginStatus.loggedIn.tone).toBe("success");
    expect(loginStatus.failed.tone).toBe("danger");
    expect(loginStatus.none.label).toBe("not linked");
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
      label: "needs sign-in",
      tone: "neutral",
    });
  });

  test("a state this page doesn't know is shown as the API names it", () => {
    const [claude] = remoteControlEntries(["claude"], { claude: "paused" });
    expect(claude?.status).toEqual({ state: "paused", label: "paused", tone: "neutral" });
  });
});

describe("remote control states", () => {
  test("a failed install and a failed session are dangers, and an install in progress is info", () => {
    const [failed] = remoteControlEntries(["t3"], { t3: "failed" });
    expect(failed?.status).toEqual({ state: "failed", label: "failed", tone: "danger" });
    const [installFailed] = remoteControlEntries(["t3"], { t3: "install-failed" });
    expect(installFailed?.status).toEqual({
      state: "install-failed",
      label: "install failed",
      tone: "danger",
    });
    const [installing] = remoteControlEntries(["t3"], { t3: "installing" });
    expect(installing?.status?.tone).toBe("info");
    const [old] = remoteControlEntries(["t3"], { t3: "waiting-install" });
    expect(old?.status?.tone).toBe("neutral");
  });
});

describe("how each harness signs in", () => {
  test("Claude uses the shared login when hatch has one, and says when it is linked", () => {
    expect(signInNote("claude", "loggedIn")).toBe("Uses your linked Claude login.");
    expect(signInNote("claude", "none")).toContain("link once");
    expect(signInNote("claude", undefined)).toContain("in the workspace");
  });

  test("Codex signs in per workspace and says why", () => {
    expect(signInNote("codex", "loggedIn")).toContain("each workspace");
    expect(signInNote("codex", "loggedIn")).toContain("doesn't allow sharing");
  });

  test("OpenCode uses the Account page's model servers before a sign-in over SSH", () => {
    expect(signInNote("opencode", undefined)).toContain("model servers");
    expect(signInNote("opencode", undefined)).toContain("SSH");
  });

  test("Scuttle approves a pairing code in each workspace", () => {
    expect(harnessLabel("scuttle")).toBe("Scuttle");
    expect(signInNote("scuttle", undefined)).toContain("pairing code once in each workspace");
  });

  test("Antigravity signs in with Google in each workspace", () => {
    expect(harnessLabel("antigravity")).toBe("Antigravity");
    expect(signInNote("antigravity", undefined)).toBe(
      "Signs in with Google once in each workspace, from its page.",
    );
  });
});
