import {
  type FleetUser,
  type FleetWorkspace,
  listFleetUsers,
  listFleetWorkspaces,
  operatorDelete,
  operatorSleep,
  operatorWake,
} from "./adminApi.ts";
import type { WorkspaceState } from "./api.ts";
import { span } from "./format.ts";

export type StateFilter = WorkspaceState | "all";
export type OperatorAction = "sleep" | "wake";

const actions: Record<OperatorAction, (name: string) => Promise<void>> = {
  sleep: operatorSleep,
  wake: operatorWake,
};

export class Fleet {
  workspaces = $state<FleetWorkspace[] | null>(null);
  users = $state<FleetUser[] | null>(null);
  owner = $state("");
  state = $state<StateFilter>("all");
  error = $state("");
  busy = $state<Record<string, OperatorAction | undefined>>({});
  failures = $state<Record<string, string>>({});

  readonly owners = $derived(
    [
      ...new Set([
        ...(this.users ?? []).map((u) => u.name),
        ...(this.workspaces ?? []).map((w) => w.owner),
      ]),
    ]
      .filter((name) => name !== "")
      .sort(),
  );

  readonly shownWorkspaces = $derived(
    (this.workspaces ?? []).filter(
      (w) =>
        (this.owner === "" || w.owner === this.owner) &&
        (this.state === "all" || w.state === this.state),
    ),
  );

  readonly shownUsers = $derived(
    (this.users ?? []).filter((u) => this.owner === "" || u.name === this.owner),
  );

  readonly counts = $derived(
    (this.workspaces ?? []).reduce<Record<WorkspaceState, number>>(
      (counts, w) => {
        counts[w.state]++;
        return counts;
      },
      { running: 0, starting: 0, suspended: 0, expired: 0 },
    ),
  );

  get starting(): boolean {
    return (this.workspaces ?? []).some((w) => w.state === "starting");
  }

  async load(): Promise<void> {
    try {
      const [workspaces, users] = await Promise.all([listFleetWorkspaces(), listFleetUsers()]);
      this.workspaces = workspaces;
      this.users = users;
      this.error = "";
    } catch (err) {
      this.error = `Couldn't load the fleet: ${message(err)}`;
    }
  }

  async act(name: string, action: OperatorAction): Promise<void> {
    this.busy[name] = action;
    delete this.failures[name];
    try {
      await actions[action](name);
      await this.load();
    } catch (err) {
      this.failures[name] = `Couldn't ${action} ${name}: ${message(err)}`;
    } finally {
      delete this.busy[name];
    }
  }

  async remove(name: string): Promise<void> {
    await operatorDelete(name);
    await this.load();
  }
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function ago(at: string | undefined, now: Date): string {
  if (!at) return "never";
  const ms = now.getTime() - new Date(at).getTime();
  return Number.isNaN(ms) ? at : `${span(Math.max(ms, 0))} ago`;
}
