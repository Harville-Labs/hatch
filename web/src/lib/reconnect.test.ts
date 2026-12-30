import { describe, expect, test, vi } from "vitest";
import type { Workspace } from "./api.ts";
import {
  canReconnect,
  describeWorking,
  reconnectEach,
  reconnectTargets,
  summarize,
  type WorkspaceReconnect,
} from "./reconnect.ts";
import type { HarnessReconnect, ReconnectOutcome } from "./reconnectApi.ts";

function workspace(name: string, extra: Partial<Workspace>): Workspace {
  const amounts = { cpu: "1", memory: "2Gi" };
  return {
    name,
    state: "running",
    image: "ghcr.io/harville-labs/hatch/workspace:latest",
    followsDefault: true,
    requests: amounts,
    limits: amounts,
    disk: "10Gi",
    docker: false,
    desktop: false,
    requested: false,
    ssh: `ssh -p 2222 ${name}@hatch.example.com`,
    ...extra,
  };
}

function answer(
  name: string,
  outcomes: Record<string, ReconnectOutcome>,
  message?: string,
): WorkspaceReconnect {
  const harnesses: HarnessReconnect[] = Object.entries(outcomes).map(([harness, outcome]) => ({
    harness,
    outcome,
    ...(outcome === "failed" ? { message } : {}),
  }));
  return { name, harnesses };
}

test("a card offers Reconnect only where a new session helps", () => {
  const states = [
    undefined,
    "installing",
    "install-failed",
    "waiting-login",
    "starting",
    "connected",
    "failed",
  ];
  expect(states.filter(canReconnect)).toEqual(["starting", "connected", "failed"]);
});

test("Reconnect all covers Remote Control workspaces, asleep or running, and leaves SSH and expired ones alone", () => {
  const remoteControl = ["claude"];
  const targets = reconnectTargets([
    workspace("runs", { remoteControl }),
    workspace("sleeps", { remoteControl, state: "suspended" }),
    workspace("ssh-asleep", { state: "suspended" }),
    workspace("ssh-none", { remoteControl: [] }),
    workspace("ended", { remoteControl, state: "expired" }),
  ]);
  expect(targets.map((w) => w.name)).toEqual(["runs", "sleeps"]);
});

test("workspaces reconnect a few at a time, and one failure stops none", async () => {
  let open = 0;
  let most = 0;
  const reconnect = vi.fn(async (name: string): Promise<HarnessReconnect[]> => {
    most = Math.max(most, ++open);
    await new Promise((done) => setTimeout(done, name === "a" ? 20 : 1));
    open--;
    if (name === "b") throw new Error("over quota");
    return [{ harness: "claude", outcome: "reconnecting" }];
  });
  const names = ["a", "b", "c", "d", "e", "f"];
  const results = await reconnectEach(names, reconnect, 2);
  expect(most).toBe(2);
  expect(reconnect).toHaveBeenCalledTimes(6);
  expect(results.map((r) => r.name)).toEqual(names);
  expect(results[1]).toEqual({ name: "b", error: "over quota" });
});

describe("the Reconnect all summary", () => {
  test("counts what reconnects and wakes, each workspace once", () => {
    const summary = summarize([
      answer("dev", { claude: "reconnecting", codex: "installing" }),
      answer("ops", { claude: "reconnecting" }),
      answer("api", { claude: "waking", codex: "waking" }),
      answer("new", { claude: "starting" }),
    ]);
    expect(summary).toEqual({
      text: "2 workspaces are reconnecting, 1 is waking, and 1 is starting already.",
      notes: [],
      failed: false,
    });
    expect(summarize([answer("api", { claude: "waking" })]).text).toBe("1 workspace is waking.");
  });

  test("names each workspace it skipped and why", () => {
    const summary = summarize([
      answer("dev", { claude: "busy", codex: "reconnecting" }),
      answer("ops", { claude: "busy", t3: "busy" }),
      answer("api", { codex: "needs-sign-in" }),
    ]);
    expect(summary.text).toBe("1 workspace is reconnecting.");
    expect(summary.notes[0]).toContain("agent is working: dev (Claude) and ops (Claude, T3 Code).");
    expect(summary.notes[1]).toBe("Needs a sign-in on the workspace's page: api (Codex).");
    expect(summary.failed).toBe(false);
  });

  test("says which failed and why, without repeating the name", () => {
    const summary = summarize([
      { name: "old", error: "workspace old: its image is too old to reconnect" },
      { name: "big", error: "workspace big can't wake: over quota" },
      answer("dev", { codex: "failed" }, "codex: its supervisor is still busy"),
      answer("odd", { codex: "failed" }),
    ]);
    expect(summary).toEqual({
      text: "No workspace was reconnected.",
      notes: [
        "Couldn't reconnect old: its image is too old to reconnect.",
        "Couldn't reconnect big: workspace big can't wake: over quota.",
        "Couldn't reconnect dev (Codex): its supervisor is still busy.",
        "Couldn't reconnect odd (Codex): hatch didn't say why.",
      ],
      failed: true,
    });
  });
});

test("the question before a forced reconnect says that it stops the agent", () => {
  expect(describeWorking("dev", ["claude"])).toEqual({
    title: "Reconnect Claude?",
    description:
      "An agent seems to be working through Claude in dev. Reconnecting stops what it is doing.",
  });
  expect(describeWorking("dev", ["claude", "codex"])).toEqual({
    title: "Reconnect Claude and Codex?",
    description:
      "Agents seem to be working through Claude and Codex in dev. Reconnecting stops what they are doing.",
  });
});
