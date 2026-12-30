import type { Workspace } from "./api.ts";
import { harnessLabel, remoteControlChoices } from "./harnesses.ts";
import type { HarnessReconnect, ReconnectOutcome } from "./reconnectApi.ts";

export type WorkspaceReconnect =
  { name: string; harnesses: HarnessReconnect[] } | { name: string; error: string };

export type ReconnectSummary = { text: string; notes: string[]; failed: boolean };

const reconnectStates = ["connected", "failed", "starting"];

export function canReconnect(state: string | undefined): boolean {
  return state !== undefined && reconnectStates.includes(state);
}

export function reconnectTargets(workspaces: Workspace[]): Workspace[] {
  return workspaces.filter(
    (w) => w.state !== "expired" && remoteControlChoices(w.remoteControl).length > 0,
  );
}

export async function reconnectEach(
  names: string[],
  reconnect: (name: string) => Promise<HarnessReconnect[]>,
  atOnce = 4,
): Promise<WorkspaceReconnect[]> {
  const results: WorkspaceReconnect[] = [];
  const queue = names.entries();
  const worker = async () => {
    for (const [i, name] of queue) {
      try {
        results[i] = { name, harnesses: await reconnect(name) };
      } catch (err) {
        results[i] = { name, error: err instanceof Error ? err.message : String(err) };
      }
    }
  };
  await Promise.all(Array.from({ length: atOnce }, worker));
  return results;
}

const listed = new Intl.ListFormat("en", { type: "conjunction" });

export function reason(message: string | undefined, subject: string): string {
  const text = message?.startsWith(`${subject}: `) ? message.slice(subject.length + 2) : message;
  if (!text) return "hatch didn't say why.";
  return /[.!?]$/.test(text) ? text : `${text}.`;
}

function counted(counts: [number, string][]): string {
  const parts = counts
    .filter(([n]) => n > 0)
    .map(([n, what], i) => {
      const noun = i > 0 ? "" : n === 1 ? "workspace " : "workspaces ";
      return `${n} ${noun}${n === 1 ? "is" : "are"} ${what}`;
    });
  return parts.length === 0 ? "No workspace was reconnected." : `${listed.format(parts)}.`;
}

export function summarize(results: WorkspaceReconnect[]): ReconnectSummary {
  const answered = results.filter((r) => "harnesses" in r);
  const count = (...outcomes: ReconnectOutcome[]) =>
    answered.filter((r) => r.harnesses.some((h) => outcomes.includes(h.outcome))).length;
  const where = (outcome: ReconnectOutcome) =>
    listed.format(answered.flatMap((r) => {
      const labels = r.harnesses
        .filter((h) => h.outcome === outcome)
        .map((h) => harnessLabel(h.harness));
      return labels.length === 0 ? [] : [`${r.name} (${labels.join(", ")})`];
    }));
  const failures = results.flatMap((r) =>
    "error" in r
      ? [`Couldn't reconnect ${r.name}: ${reason(r.error, `workspace ${r.name}`)}`]
      : r.harnesses
          .filter((h) => h.outcome === "failed")
          .map(
            (h) =>
              `Couldn't reconnect ${r.name} (${harnessLabel(h.harness)}): ${reason(h.message, h.harness)}`,
          ),
  );
  const notes: string[] = [];
  if (count("busy") > 0) {
    notes.push(
      `Skipped because an agent is working: ${where("busy")}. To reconnect anyway, use Reconnect on the workspace's page.`,
    );
  }
  if (count("needs-sign-in") > 0) {
    notes.push(`Needs a sign-in on the workspace's page: ${where("needs-sign-in")}.`);
  }
  return {
    text: counted([
      [count("reconnecting", "installing"), "reconnecting"],
      [count("waking"), "waking"],
      [count("starting"), "starting already"],
    ]),
    notes: [...notes, ...failures],
    failed: failures.length > 0,
  };
}

export function describeWorking(
  workspace: string,
  harnesses: string[],
): { title: string; description: string } {
  const apps = listed.format(harnesses.map(harnessLabel));
  const [agent, it] =
    harnesses.length === 1 ? ["An agent seems", "it is"] : ["Agents seem", "they are"];
  return {
    title: `Reconnect ${apps}?`,
    description: `${agent} to be working through ${apps} in ${workspace}. Reconnecting stops what ${it} doing.`,
  };
}
