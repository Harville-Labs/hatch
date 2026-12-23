import type { SshKey } from "./api.ts";
import { ago, expiry } from "./format.ts";

export type Computer = {
  key: SshKey;
  name: string;
  origin?: string;
  connected?: string;
  lastUsed: string;
  expiry?: string;
  expired: boolean;
};

export type KeyGroups = { computers: Computer[]; keys: SshKey[] };

export function keyGroups(keys: SshKey[], now: Date): KeyGroups {
  const computers: Computer[] = [];
  const manual: SshKey[] = [];
  for (const key of keys) {
    if (key.computer === undefined || key.computer === "") {
      manual.push(key);
      continue;
    }
    const ends = expiry(key.expiresAt, now);
    computers.push({
      key,
      name: key.computer,
      origin: key.origin,
      connected: ago("Connected", key.connectedAt, now),
      lastUsed: ago("Last used", key.lastUsedAt, now) ?? "No login recorded",
      expiry: ends.text,
      expired: key.expired === true || ends.past,
    });
  }
  computers.sort((a, b) => Number(a.expired) - Number(b.expired) || a.name.localeCompare(b.name));
  return { computers, keys: manual };
}

export function usableKeys(keys: SshKey[], now: Date): number {
  const { computers, keys: manual } = keyGroups(keys, now);
  return manual.length + computers.filter((computer) => !computer.expired).length;
}
