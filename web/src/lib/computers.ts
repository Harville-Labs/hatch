import type { SshKey } from "./api.ts";
import { span } from "./format.ts";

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

function ago(label: string, at: string | undefined, now: Date): string | undefined {
	if (at === undefined) return undefined;
	const ms = now.getTime() - new Date(at).getTime();
	return Number.isNaN(ms) ? undefined : `${label} ${span(Math.max(ms, 0))} ago`;
}

function expiry(at: string | undefined, now: Date): { text?: string; past: boolean } {
	if (at === undefined) return { past: false };
	const left = new Date(at).getTime() - now.getTime();
	if (Number.isNaN(left)) return { past: false };
	if (left <= 0) return { text: `Expired ${span(-left)} ago`, past: true };
	return { text: `Expires in ${span(left)}`, past: false };
}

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
