import { beforeEach, expect, test, vi } from "vitest";
import type { FleetUser, FleetWorkspace } from "./adminApi.ts";

const api = vi.hoisted(() => ({
  listFleetWorkspaces: vi.fn(),
  listFleetUsers: vi.fn(),
  operatorSleep: vi.fn(),
  operatorWake: vi.fn(),
  operatorDelete: vi.fn(),
}));
vi.mock("./adminApi.ts", () => api);

const { Fleet } = await import("./fleet.svelte.ts");

function workspace(name: string, owner: string, state: FleetWorkspace["state"]): FleetWorkspace {
  return {
    name,
    owner,
    state,
    image: "ghcr.io/harville-labs/hatch/workspace:v0.1.5",
    size: "small",
    limits: { cpu: "1", memory: "2Gi" },
    disk: "10Gi",
    docker: false,
    desktop: false,
    requested: false,
    createdAt: "2026-12-01T10:00:00Z",
  };
}

function user(name: string, workspaces: number): FleetUser {
  const totals = { workspaces, cpu: "1", memory: "2Gi", storage: "10Gi", gpu: 0 };
  return { name, quota: { quota: totals, used: totals }, keys: 1, computers: 0, web: true };
}

const fleet = [
  workspace("api-dev", "ada", "running"),
  workspace("notebook", "ada", "suspended"),
  workspace("scratch", "bob", "running"),
  workspace("orphan", "mallory", "expired"),
];

beforeEach(() => {
  vi.resetAllMocks();
  api.listFleetWorkspaces.mockResolvedValue(fleet);
  api.listFleetUsers.mockResolvedValue([user("ada", 2), user("bob", 1), user("carol", 0)]);
});

test("filters workspaces by owner and state together, and users by owner", async () => {
  const f = new Fleet();
  await f.load();
  expect(f.shownWorkspaces.map((w) => w.name)).toEqual([
    "api-dev",
    "notebook",
    "scratch",
    "orphan",
  ]);

  f.owner = "ada";
  expect(f.shownWorkspaces.map((w) => w.name)).toEqual(["api-dev", "notebook"]);
  expect(f.shownUsers.map((u) => u.name)).toEqual(["ada"]);

  f.state = "running";
  expect(f.shownWorkspaces.map((w) => w.name)).toEqual(["api-dev"]);

  f.owner = "";
  expect(f.shownWorkspaces.map((w) => w.name)).toEqual(["api-dev", "scratch"]);
  expect(f.shownUsers).toHaveLength(3);
});

test("offers every User and every workspace owner, even one with no User, to filter by", async () => {
  const f = new Fleet();
  await f.load();
  expect(f.owners).toEqual(["ada", "bob", "carol", "mallory"]);
  expect(f.counts).toEqual({ running: 2, starting: 0, suspended: 1, expired: 1 });
});

test("an action reloads the fleet, and a refused one is shown against its workspace only", async () => {
  const f = new Fleet();
  await f.load();
  api.operatorSleep.mockResolvedValueOnce(undefined);
  await f.act("scratch", "sleep");
  expect(api.operatorSleep).toHaveBeenCalledWith("scratch");
  expect(api.listFleetWorkspaces).toHaveBeenCalledTimes(2);
  expect(f.busy.scratch).toBeUndefined();

  api.operatorWake.mockRejectedValueOnce(new Error("no workspace with that name"));
  await f.act("notebook", "wake");
  expect(f.failures).toEqual({ notebook: "Couldn't wake notebook: no workspace with that name" });
  expect(f.error).toBe("");
});

test("a refused load keeps what was shown and says why", async () => {
  const f = new Fleet();
  await f.load();
  api.listFleetUsers.mockRejectedValueOnce(new Error("only an operator may see every User"));
  await f.load();
  expect(f.workspaces).toHaveLength(4);
  expect(f.error).toBe("Couldn't load the fleet: only an operator may see every User");
});

test("says how long ago something happened, and never for nothing", async () => {
  const { ago } = await import("./fleet.svelte.ts");
  const now = new Date("2026-12-14T12:00:00Z");
  expect(ago("2026-12-14T09:30:00Z", now)).toBe("2h 30m ago");
  expect(ago(undefined, now)).toBe("never");
});
