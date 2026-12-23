import type { TaskState } from "./api.ts";
import type { Tone } from "./format.ts";

export const taskTone: Record<TaskState, Tone> = {
  queued: "neutral",
  running: "info",
  succeeded: "success",
  failed: "danger",
  cancelled: "neutral",
};

export const resultLimit = 280;

export function resultPreview(result: string | undefined, limit = resultLimit): string {
  const text = (result ?? "").replace(/\s+/g, " ").trim();
  if (text.length <= limit) return text;
  return `${text.slice(0, limit - 1).trimEnd()}…`;
}
