import type { ApiToken } from "./api.ts";
import { ago, expiry } from "./format.ts";

export type Lifetime = { label: string; expiresIn: string };

export const lifetimes: Lifetime[] = [
  { label: "30 days", expiresIn: "720h" },
  { label: "90 days", expiresIn: "2160h" },
  { label: "1 year", expiresIn: "8760h" },
];

export const defaultLifetime = "720h";

const tokenName = /^[A-Za-z0-9][A-Za-z0-9._ -]{0,62}$/;

export function tokenNameProblem(name: string): string | null {
  if (name === "" || tokenName.test(name)) return null;
  if (name.length > 63) return "Keep it to 63 characters or fewer.";
  if (!/^[A-Za-z0-9]/.test(name)) return "Start with a letter or a digit.";
  return "Use letters, digits, spaces, dots, dashes and underscores only.";
}

export function describeToken(token: ApiToken, now: Date): string {
  const ends = expiry(token.expiresAt, now);
  return [ago("Created", token.createdAt, now), ends.text].filter(Boolean).join(" · ");
}

export function installCommand(origin: string): string {
  return `curl -fsSL ${origin}/install | sh`;
}
