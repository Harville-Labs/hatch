import { describe, expect, test } from "vitest";
import type { Login } from "./api.ts";
import { forgeStatus, forgeStep, scopeMeaning } from "./forges.ts";

function login(harness: string, state: Login["state"], extra: Partial<Login> = {}): Login {
  return { harness, state, ...extra };
}

describe("forge steps", () => {
  test("an unlinked forge asks for a host, and a failed one says so", () => {
    expect(forgeStep(login("github", "none", { host: "github.com" }))).toEqual({
      step: "unlinked",
      failed: false,
    });
    expect(forgeStep(login("gitlab", "failed"))).toEqual({ step: "unlinked", failed: true });
    expect(forgeStatus(login("gitlab", "failed"))).toEqual({
      label: "didn't link",
      tone: "danger",
    });
  });

  test("GitHub shows gh's device code and its page once both arrive", () => {
    const waiting = login("github", "pending", { url: "https://github.com/login/device" });
    expect(forgeStep(waiting)).toEqual({ step: "starting" });
    expect(forgeStep({ ...waiting, userCode: "4F2A-9C1B" })).toEqual({
      step: "device",
      code: "4F2A-9C1B",
      url: "https://github.com/login/device",
    });
    expect(forgeStatus({ ...waiting, userCode: "4F2A-9C1B" }).label).toBe("waiting for you");
  });

  test("GitLab sends the owner to its token page and asks for the token", () => {
    const page =
      "https://gitlab.com/-/user_settings/personal_access_tokens?name=hatch&scopes=api,write_repository";
    expect(forgeStep(login("gitlab", "pending", { url: page }))).toEqual({
      step: "token",
      url: page,
    });
    expect(forgeStep(login("gitlab", "pending"))).toEqual({ step: "starting" });
  });

  test("a link that isn't https is never offered", () => {
    expect(forgeStep(login("gitlab", "pending", { url: "javascript:alert(1)" }))).toEqual({
      step: "starting",
    });
    expect(forgeStep(login("github", "pending", {
      url: "http://github.com/login/device",
      userCode: "4F2A-9C1B",
    }))).toEqual({
      step: "starting",
    });
  });

  test("a linked forge names the account and host", () => {
    const linked = login("github", "loggedIn", { account: "octo", host: "ghes.example.com" });
    expect(forgeStep(linked)).toEqual({
      step: "linked",
      account: "octo",
      host: "ghes.example.com",
    });
    expect(forgeStatus(linked)).toEqual({ label: "linked as @octo", tone: "success" });
  });

  test("each scope says what the agent may do with it", () => {
    expect(scopeMeaning("workflow")).toBe("change GitHub Actions workflows");
    expect(scopeMeaning("write_repository")).toBe("pull and push over HTTPS");
    expect(scopeMeaning("unknown_scope")).toBe("unknown_scope");
  });
});
