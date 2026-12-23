import { describe, expect, test } from "vitest";
import type { Workspace } from "./api.ts";
import { countByState, filterWorkspaces } from "./filter.ts";

function workspace(
  name: string,
  state: Workspace["state"],
  extra: Partial<Workspace> = {},
): Workspace {
  return {
    name,
    state,
    image: "ghcr.io/harville-labs/hatch/workspace:v1",
    size: "small",
    requests: { cpu: "500m", memory: "2Gi" },
    limits: { cpu: "1", memory: "2Gi" },
    disk: "10Gi",
    docker: false,
    desktop: false,
    requested: false,
    followsDefault: false,
    ssh: `ssh ${name}`,
    ...extra,
  };
}

const list = [
  workspace("api-refactor", "running", { remoteControl: ["claude"] }),
  workspace("billing-spike", "suspended"),
  workspace("docs-site", "starting", { image: "ghcr.io/acme/node:22" }),
  workspace("old-demo", "expired"),
];

const names = (ws: Workspace[]) => ws.map((w) => w.name);

describe("workspace filter", () => {
  test("an empty query and All keep every workspace in order", () => {
    expect(names(filterWorkspaces(list, "  ", "all"))).toEqual(names(list));
  });

  test("Running keeps starting workspaces and Asleep keeps expired ones", () => {
    expect(names(filterWorkspaces(list, "", "running"))).toEqual(["api-refactor", "docs-site"]);
    expect(names(filterWorkspaces(list, "", "asleep"))).toEqual(["billing-spike", "old-demo"]);
  });

  test("the query matches name, image and Remote Control harness, ignoring case", () => {
    expect(names(filterWorkspaces(list, "BILLING", "all"))).toEqual(["billing-spike"]);
    expect(names(filterWorkspaces(list, "node:22", "all"))).toEqual(["docs-site"]);
    expect(names(filterWorkspaces(list, "claude", "all"))).toEqual(["api-refactor"]);
  });

  test("every word of the query must match", () => {
    expect(names(filterWorkspaces(list, "demo old", "all"))).toEqual(["old-demo"]);
    expect(names(filterWorkspaces(list, "demo api", "all"))).toEqual([]);
  });

  test("query and state combine", () => {
    expect(names(filterWorkspaces(list, "docs", "asleep"))).toEqual([]);
  });

  test("counts follow the same states as the filter", () => {
    expect(countByState(list)).toEqual({ all: 4, running: 2, asleep: 2 });
  });
});
