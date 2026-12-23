import type { Workspace } from "./api.ts";

export const stateFilters = [
  { value: "all", label: "All" },
  { value: "running", label: "Running" },
  { value: "asleep", label: "Asleep" },
] as const;

export type StateFilter = (typeof stateFilters)[number]["value"];

export const filterFrom = 4;

const matchesState: Record<StateFilter, (w: Workspace) => boolean> = {
  all: () => true,
  running: (w) => w.state === "running" || w.state === "starting",
  asleep: (w) => w.state === "suspended" || w.state === "expired",
};

function haystack(w: Workspace): string {
  return [w.name, w.image, w.size ?? "", ...(w.remoteControl ?? [])].join(" ").toLowerCase();
}

export function filterWorkspaces(
  workspaces: Workspace[],
  query: string,
  state: StateFilter,
): Workspace[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return workspaces.filter((w) => {
    if (!matchesState[state](w)) return false;
    const text = haystack(w);
    return words.every((word) => text.includes(word));
  });
}

export function countByState(workspaces: Workspace[]): Record<StateFilter, number> {
  return {
    all: workspaces.length,
    running: workspaces.filter(matchesState.running).length,
    asleep: workspaces.filter(matchesState.asleep).length,
  };
}
