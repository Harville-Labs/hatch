import { describe, expect, test } from "vitest";
import {
  describeScope,
  describeToken,
  installCommand,
  lifetimes,
  tokenNameProblem,
} from "./tokens.ts";

const now = new Date("2026-12-18T12:00:00Z");

describe("token names", () => {
  test("names the server accepts have no problem", () => {
    for (const name of ["", "grok", "Grok bot 2", "ci.release_v1-a"]) {
      expect(tokenNameProblem(name)).toBeNull();
    }
  });

  test("a name that starts with punctuation says how to start it", () => {
    expect(tokenNameProblem("-grok")).toBe("Start with a letter or a digit.");
  });

  test("a name with other characters lists the ones allowed", () => {
    expect(tokenNameProblem("grok/bot")).toMatch(/letters, digits, spaces/);
  });

  test("a name longer than 63 characters says the limit", () => {
    expect(tokenNameProblem("a".repeat(64))).toMatch(/63 characters/);
  });
});

describe("token lifetimes", () => {
  test("offers 30 days first, then 90 days and a year, within the server's 8760h cap", () => {
    expect(lifetimes.map((l) => l.expiresIn)).toEqual(["720h", "2160h", "8760h"]);
  });
});

describe("token lines", () => {
  test("a live token says when it was made and when it expires", () => {
    const line = describeToken(
      {
        name: "grok",
        createdAt: "2026-12-15T12:00:00Z",
        expiresAt: "2027-01-14T12:00:00Z",
        expired: false,
      },
      now,
    );
    expect(line).toBe("Created 3d ago · Expires in 27d");
  });

  test("an expired token says how long ago it expired", () => {
    const line = describeToken(
      {
        name: "old",
        createdAt: "2026-11-01T12:00:00Z",
        expiresAt: "2026-12-01T12:00:00Z",
        expired: true,
      },
      now,
    );
    expect(line).toBe("Created 47d ago · Expired 17d ago");
  });
});

describe("install command", () => {
  test("pipes the install script from this hatch's origin to sh", () => {
    expect(installCommand("https://hatch.example.com")).toBe(
      "curl -fsSL https://hatch.example.com/install | sh",
    );
  });
});

describe("app scopes", () => {
  test("every scope hatch gives says what it allows, and an unknown one shows its name", () => {
    for (const scope of ["read", "workspaces", "tasks", "ssh"]) {
      expect(describeScope(scope)).not.toBe(scope);
    }
    expect(describeScope("later")).toBe("later");
  });
});
