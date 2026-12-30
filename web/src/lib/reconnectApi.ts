import { z } from "zod/mini";
import { call, jsonBody, signInAgain, workspacePath } from "./api.ts";

export const reconnectOutcomes = [
  "reconnecting",
  "installing",
  "waking",
  "starting",
  "busy",
  "needs-sign-in",
  "failed",
] as const;

const harnessReconnect = z.object({
  harness: z.string(),
  outcome: z.enum(reconnectOutcomes),
  message: z.optional(z.string()),
});
const reconnected = z.object({ harnesses: z.array(harnessReconnect) });

export type HarnessReconnect = z.infer<typeof harnessReconnect>;
export type ReconnectOutcome = HarnessReconnect["outcome"];

/** Reconnects one Remote Control harness of a workspace, or all of them. */
export async function reconnectWorkspace(
  name: string,
  input: { harness?: string; force?: boolean } = {},
): Promise<HarnessReconnect[]> {
  const answer = call(reconnected, workspacePath(name, "/reconnect"), jsonBody("POST", input));
  return (await answer.catch(signInAgain)).harnesses;
}
