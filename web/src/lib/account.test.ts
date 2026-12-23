import { describe, expect, test } from "vitest";
import { envNameProblem, quickPicks, summarizeKeyLine } from "./account.ts";

const ed25519 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl";

describe("key lines", () => {
  test("an empty box has nothing to summarize", () => {
    expect(summarizeKeyLine("  \n")).toEqual({ kind: "empty" });
  });

  test("a public key line shows its type and comment", () => {
    expect(summarizeKeyLine(`${ed25519} ada@laptop\n`)).toEqual({
      kind: "key",
      type: "ssh-ed25519",
      comment: "ada@laptop",
    });
  });

  test("a comment with spaces is kept whole, and a missing one is empty", () => {
    expect(summarizeKeyLine(`${ed25519} work laptop`)).toMatchObject({ comment: "work laptop" });
    expect(summarizeKeyLine(ed25519)).toMatchObject({ comment: "" });
  });

  test("a private key is caught before it leaves the browser, with a pointer to the .pub file", () => {
    const result = summarizeKeyLine(
      "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----",
    );
    expect(result).toMatchObject({ kind: "private", message: expect.stringContaining(".pub") });
  });

  test("several keys at once are flagged", () => {
    expect(summarizeKeyLine(`${ed25519} a\n${ed25519} b`)).toMatchObject({ kind: "problem" });
  });

  test("a line with authorized_keys options is flagged", () => {
    expect(summarizeKeyLine(`no-pty ${ed25519}`)).toMatchObject({
      kind: "problem",
      message: expect.stringContaining("options"),
    });
  });

  test("a type with no key after it is flagged", () => {
    expect(summarizeKeyLine("ssh-ed25519")).toMatchObject({ kind: "problem" });
    expect(summarizeKeyLine("ssh-ed25519 not-base64!")).toMatchObject({ kind: "problem" });
  });
});

describe("environment variable names", () => {
  test("POSIX names pass, and an empty field shows no problem yet", () => {
    for (const name of ["GH_TOKEN", "_private", "a1", ""]) expect(envNameProblem(name)).toBeNull();
  });

  test("a leading digit is named as the problem", () => {
    expect(envNameProblem("1PASSWORD")).toContain("digit");
  });

  test("dashes, spaces, dots and equals signs are refused", () => {
    for (const name of ["GH-TOKEN", "GH TOKEN", "a.b", "A=B"]) {
      expect(envNameProblem(name)).not.toBeNull();
    }
  });

  test("every quick pick is a valid name", () => {
    for (const pick of quickPicks) expect(envNameProblem(pick.name)).toBeNull();
  });
});
