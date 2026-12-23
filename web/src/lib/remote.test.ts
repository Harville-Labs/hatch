import { describe, expect, test } from "vitest";
import type { SignIn } from "./api.ts";
import { openLink, progress, signInDestination } from "./remote.ts";

describe("remote control progress", () => {
  const labels = (shown: ReturnType<typeof progress>) =>
    shown.kind === "steps" ? shown.steps.map((step) => step.label) : [];

  test("each state marks the step the harness is on", () => {
    const at = (state: string | undefined) => progress("codex", "running", state);
    expect(at(undefined)).toMatchObject({ current: 0, failed: false });
    expect(at("installing")).toMatchObject({ current: 1, failed: false });
    expect(at("waiting-login")).toMatchObject({ current: 2, failed: false });
    expect(at("starting")).toMatchObject({ current: 3, failed: false });
    expect(at("connected")).toMatchObject({ current: 4, failed: false });
    expect(labels(at("connected"))).toEqual([
      "Workspace running",
      "Installed",
      "Signed in",
      "Connected",
    ]);
  });

  test("installing spins on the install step and names it Installing", () => {
    const installing = progress("claude", "running", "installing");
    expect(installing).toMatchObject({ kind: "steps", current: 1, failed: false });
    expect(labels(installing)[1]).toBe("Installing");
    expect(installing.kind === "steps" && installing.summary).toBe(
      "Installing Claude in the workspace.",
    );
  });

  test("a failed install fails at the install step and says it gave up", () => {
    const failed = progress("t3", "running", "install-failed");
    expect(failed).toMatchObject({ kind: "steps", current: 1, failed: true });
    expect(labels(failed)[1]).toBe("Install failed");
    expect(failed.kind === "steps" && failed.summary).toContain("couldn't be installed");
  });

  test("a failed harness fails at the connect step and says it keeps stopping", () => {
    const failed = progress("t3", "running", "failed");
    expect(failed).toMatchObject({ kind: "steps", current: 3, failed: true });
    expect(failed.kind === "steps" && failed.summary).toContain(
      "keeps stopping before it connects",
    );
  });

  test("a sleeping workspace shows no progress, whatever it last reported", () => {
    expect(progress("claude", "suspended", "connected")).toEqual({ kind: "asleep" });
    expect(progress("claude", "expired", undefined)).toEqual({ kind: "asleep" });
  });

  test("a state hatch doesn't know waits at the start step instead of claiming progress", () => {
    expect(progress("claude", "starting", "waiting-install")).toMatchObject({ current: 0 });
  });
});

describe("where a harness signs in", () => {
  test("a shared login is linked on the Account page", () => {
    expect(signInDestination({ shared: true, web: true })).toBe("account");
  });

  test("a harness hatch signs in from the web signs in on the workspace page", () => {
    expect(signInDestination({ shared: false, web: true })).toBe("workspace");
  });

  test("a harness hatch can't sign in from the web signs in over SSH", () => {
    expect(signInDestination({ shared: false, web: false })).toBe("ssh");
  });
});

describe("the open button of a connected harness", () => {
  const base: SignIn = { harness: "claude", signedIn: "yes", shared: true, web: true };

  test("nothing to open until it is connected", () => {
    expect(
      openLink({ ...base, remoteControl: "starting", app: "https://claude.ai/code" }, "dev"),
    ).toBeNull();
  });

  test("Claude opens its environment's own link, found by the workspace name", () => {
    const link = openLink(
      {
        ...base,
        remoteControl: "connected",
        remoteControlUrl: "https://claude.ai/code?environment=env_1",
        app: "https://claude.ai/code",
      },
      "dev",
    );
    expect(link).toEqual({
      href: "https://claude.ai/code?environment=env_1",
      label: "Open in Claude",
      lookFor: "dev",
    });
  });

  test("Codex opens ChatGPT and names the machine to look for", () => {
    const link = openLink(
      {
        ...base,
        harness: "codex",
        remoteControl: "connected",
        remoteControlName: "hatch-dev",
        app: "https://chatgpt.com/codex",
      },
      "dev",
    );
    expect(link).toEqual({
      href: "https://chatgpt.com/codex",
      label: "Open ChatGPT",
      lookFor: "hatch-dev",
    });
  });

  test("Antigravity opens its dashboard and names no machine, since each CLI session gets a new name", () => {
    const link = openLink(
      {
        ...base,
        harness: "antigravity",
        remoteControl: "connected",
        app: "https://antigravity.google.com",
      },
      "dev",
    );
    expect(link).toEqual({ href: "https://antigravity.google.com", label: "Open Antigravity" });
  });

  test("T3 Code opens its app", () => {
    const link = openLink(
      { ...base, harness: "t3", remoteControl: "connected", app: "https://app.t3.codes" },
      "dev",
    );
    expect(link?.label).toBe("Open T3 Code");
  });

  test("a harness with no app, or a link that isn't https, gets no button", () => {
    expect(
      openLink({ ...base, harness: "opencode", remoteControl: "connected" }, "dev"),
    ).toBeNull();
    expect(
      openLink({ ...base, remoteControl: "connected", app: "javascript:alert(1)" }, "dev"),
    ).toBeNull();
  });
});
