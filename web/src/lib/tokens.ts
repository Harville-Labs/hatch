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
  const made = ago(token.scopes ? "Connected" : "Created", token.createdAt, now);
  return [made, ends.text].filter(Boolean).join(" · ");
}

const scopes: Record<string, string> = {
  read: "See your workspaces, their agent tasks and answers, your templates and your quota",
  workspaces:
    "Create, change, wake, sleep and delete workspaces, including their files. A new one can run a setup command with your credentials",
  tasks: "Start and stop agents in your workspaces, with your credentials and agent logins",
  ssh: "Log in to all your workspaces and to hatch over SSH, which lets it do almost anything you can",
};

export function describeScope(scope: string): string {
  return scopes[scope] ?? scope;
}

export function installCommand(origin: string): string {
  return `curl -fsSL ${origin}/install | sh`;
}
