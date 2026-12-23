import type { Tone } from "./format.ts";
import type { ModelCheck, ModelServer } from "./modelServersApi.ts";

export const maxServerModels = 64;

const namePattern = /^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$/;

export function serverNameProblem(name: string): string | null {
  if (name === "") return null;
  if (name === "opencode") return "opencode is OpenCode's own provider; pick another name.";
  if (!namePattern.test(name)) {
    return "Use 1 to 32 lowercase letters, digits and hyphens, starting with a letter.";
  }
  return null;
}

export function baseURLProblem(value: string): string | null {
  if (value === "") return null;
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    return "Give the whole URL, starting with http:// or https://.";
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return "Use http:// or https://.";
  if (url.username || url.password) return "Leave the user and password out; put a key in API key.";
  if (url.search || url.hash) return "Leave the query and fragment out.";
  return null;
}

export type ServerStatus = { label: string; tone: Tone; pulse: boolean };

export function serverStatus(server: ModelServer, check: ModelCheck | undefined): ServerStatus {
  switch (check?.server === server.name ? check.state : undefined) {
    case "checking":
      return { label: "checking", tone: "info", pulse: true };
    case "unreachable":
      return { label: "can't reach", tone: "danger", pulse: false };
    case "refused":
      return { label: "key refused", tone: "danger", pulse: false };
    case "invalid":
      return { label: "not a model list", tone: "danger", pulse: false };
    case "failed":
      return { label: "check failed", tone: "danger", pulse: false };
  }
  if (server.models.length === 0) return { label: "pick models", tone: "neutral", pulse: false };
  const count = server.models.length;
  return { label: `${count} model${count === 1 ? "" : "s"}`, tone: "success", pulse: false };
}

/** The models offered to pick from: what the server listed, then any saved that it no longer lists. */
export function offeredModels(server: ModelServer, check: ModelCheck | undefined): string[] {
  const listed =
    check?.server === server.name && check.state === "reachable" ? (check.models ?? []) : [];
  return [...listed, ...server.models.filter((m) => !listed.includes(m))];
}

/** The models ticked at first: the saved ones, or every listed one when there are few. */
export function initialPicks(server: ModelServer, offered: string[]): string[] {
  if (server.models.length > 0) return server.models;
  return offered.length <= 8 ? offered : [];
}

/** Model IDs typed by hand, one per line or separated by commas. */
export function parseModelIDs(text: string): string[] {
  const ids = text
    .split(/[\s,]+/)
    .map((id) => id.trim())
    .filter((id) => id !== "");
  return [...new Set(ids)];
}

export function samePicks(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((m) => b.includes(m));
}
