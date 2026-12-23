import type { Login } from "./api.ts";
import type { Tone } from "./format.ts";
import { signInUrl } from "./harnesses.ts";

export const forgeNames = ["github", "gitlab"] as const;
export type ForgeName = (typeof forgeNames)[number];

type Forge = { label: string; cli: string; hostHint: string };

export const forges: Record<ForgeName, Forge> = {
  github: {
    label: "GitHub",
    cli: "gh",
    hostHint: "github.com, or your GitHub Enterprise Server's host.",
  },
  gitlab: {
    label: "GitLab",
    cli: "glab",
    hostHint: "gitlab.com, or your self-managed GitLab's host.",
  },
};

const scopeMeanings: Record<string, string> = {
  repo: "read and push every repository you can, private ones included",
  "read:org": "read your organizations and teams",
  gist: "read and write your gists",
  workflow: "change GitHub Actions workflows",
  api: "use the whole GitLab API as you, in every group and project you can",
  write_repository: "pull and push over HTTPS",
};

export function scopeMeaning(scope: string): string {
  return scopeMeanings[scope] ?? scope;
}

export type ForgeStep =
  | { step: "unlinked"; failed: boolean }
  | { step: "starting" }
  | { step: "device"; code: string; url: string }
  | { step: "token"; url: string }
  | { step: "linked"; account: string; host: string };

export function forgeStep(login: Login): ForgeStep {
  const url = signInUrl(login.url);
  switch (login.state) {
    case "none":
    case "failed":
      return { step: "unlinked", failed: login.state === "failed" };
    case "loggedIn":
      return { step: "linked", account: login.account ?? "", host: login.host ?? "" };
    case "pending":
      if (url !== undefined && login.userCode) return { step: "device", code: login.userCode, url };
      if (url !== undefined && login.harness === "gitlab") return { step: "token", url };
      return { step: "starting" };
  }
}

export function forgeStatus(login: Login): { label: string; tone: Tone } {
  const step = forgeStep(login);
  switch (step.step) {
    case "linked":
      return { label: step.account ? `linked as @${step.account}` : "linked", tone: "success" };
    case "unlinked":
      return step.failed
        ? { label: "didn't link", tone: "danger" }
        : { label: "not linked", tone: "neutral" };
    case "starting":
      return { label: "starting", tone: "info" };
    default:
      return { label: "waiting for you", tone: "info" };
  }
}
