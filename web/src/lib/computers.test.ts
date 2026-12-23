import { describe, expect, test } from "vitest";
import type { SshKey } from "./api.ts";
import { keyGroups, usableKeys } from "./computers.ts";

const now = new Date("2026-12-13T12:00:00Z");
const day = 86_400_000;
const at = (ms: number) => new Date(now.getTime() + ms).toISOString();

const key = (fingerprint: string, extra: Partial<SshKey> = {}): SshKey => ({
  fingerprint,
  type: "ssh-ed25519",
  comment: "",
  line: `ssh-ed25519 AAAA ${fingerprint}`,
  ...extra,
});

describe("keys grouped by computer", () => {
  test("a key an agent connected is listed under its computer, a pasted key on its own", () => {
    const groups = keyGroups(
      [
        key("a", {
          computer: "laptop",
          origin: "claude-code 2.1.3",
          connectedAt: at(-2 * day),
          lastUsedAt: at(-3 * 3_600_000),
          expiresAt: at(28 * day),
        }),
        key("b"),
      ],
      now,
    );
    expect(groups.computers).toHaveLength(1);
    expect(groups.computers[0]).toMatchObject({
      name: "laptop",
      origin: "claude-code 2.1.3",
      connected: "Connected 2d ago",
      lastUsed: "Last used 3h ago",
      expiry: "Expires in 28d",
      expired: false,
    });
    expect(groups.keys.map((k) => k.fingerprint)).toEqual(["b"]);
  });

  test("a computer whose key never logged in says so", () => {
    const { computers } = keyGroups([key("a", { computer: "new", expiresAt: at(day) })], now);
    expect(computers[0]?.lastUsed).toBe("No login recorded");
  });

  test("a computer is expired when the API says so or its time has passed", () => {
    const { computers } = keyGroups(
      [
        key("a", { computer: "old", expiresAt: at(-10 * day) }),
        key("b", { computer: "flagged", expired: true }),
      ],
      now,
    );
    expect(computers.every((computer) => computer.expired)).toBe(true);
    expect(computers.find((c) => c.name === "old")?.expiry).toBe("Expired 10d ago");
  });

  test("working computers come before expired ones", () => {
    const { computers } = keyGroups(
      [
        key("a", { computer: "aaa", expired: true }),
        key("b", { computer: "zzz", expiresAt: at(day) }),
      ],
      now,
    );
    expect(computers.map((c) => c.name)).toEqual(["zzz", "aaa"]);
  });

  test("expired computers don't count as a way to connect", () => {
    expect(usableKeys([key("a", { computer: "old", expired: true })], now)).toBe(0);
    expect(usableKeys([key("a", { computer: "old", expired: true }), key("b")], now)).toBe(1);
  });
});
