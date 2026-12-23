import { describe, expect, test } from "vitest";
import type { Workspace } from "./api.ts";
import { applied, editForm, podEffect, restartFinished, updateBody } from "./edit.ts";

const workspace: Workspace = {
  name: "dev",
  state: "running",
  image: "ghcr.io/harville-labs/hatch/workspace:v1",
  size: "small",
  requests: { cpu: "500m", memory: "2Gi" },
  limits: { cpu: "1", memory: "2Gi" },
  disk: "10Gi",
  docker: false,
  desktop: false,
  requested: false,
  followsDefault: false,
  ssh: "ssh dev",
  remoteControl: ["claude"],
};

const both = ["claude", "codex"];

describe("edit body", () => {
  test("an untouched form changes nothing", () => {
    const body = updateBody(workspace, editForm(workspace), both);
    expect(body).toEqual({});
    expect(podEffect(body)).toBe("none");
  });

  test("only the fields that changed are sent", () => {
    const form = {
      ...editForm(workspace),
      image: " ghcr.io/harville-labs/hatch/workspace:v2 ",
      size: "small",
    };
    expect(updateBody(workspace, form, both)).toEqual({
      image: "ghcr.io/harville-labs/hatch/workspace:v2",
    });
  });

  test("a pinned workspace set back to the default sends default and restarts the pod", () => {
    const body = updateBody(workspace, { ...editForm(workspace), followDefault: true }, both);
    expect(body).toEqual({ image: "default" });
    expect(podEffect(body)).toBe("restart");
  });

  test("a following workspace stays following until a specific image is picked", () => {
    const following = { ...workspace, followsDefault: true };
    expect(updateBody(following, editForm(following), both)).toEqual({});
    const pinned = { ...editForm(following), followDefault: false };
    expect(updateBody(following, pinned, both)).toEqual({ image: workspace.image });
  });

  test("a ttl is sent as typed, and 0 removes the expiry", () => {
    expect(updateBody(workspace, { ...editForm(workspace), ttl: "0" }, both)).toEqual({ ttl: "0" });
    expect(podEffect({ ttl: "8h" })).toBe("none");
  });

  test("picking Off turns remote control off with an empty list", () => {
    const form = { ...editForm(workspace), remoteControl: "" };
    expect(updateBody(workspace, form, both)).toEqual({ remoteControl: [] });
  });

  test("picking another harness replaces the one it runs and restarts the pod", () => {
    const form = { ...editForm(workspace), remoteControl: "codex" };
    const body = updateBody(workspace, form, both);
    expect(body).toEqual({ remoteControl: ["codex"] });
    expect(podEffect(body)).toBe("restart");
  });

  test("a server that offers no remote control never gets the field", () => {
    const form = { ...editForm(workspace), remoteControl: "" };
    expect(updateBody(workspace, form, [])).toEqual({});
  });

  describe("a workspace that already runs several harnesses", () => {
    const several = { ...workspace, remoteControl: ["codex", "claude"] };

    test("starts with no pick and keeps its list until one is picked", () => {
      expect(editForm(several).remoteControl).toBeNull();
      expect(updateBody(several, editForm(several), both)).toEqual({});
    });

    test("picking one replaces the whole list with it", () => {
      const form = { ...editForm(several), remoteControl: "claude" };
      expect(updateBody(several, form, both)).toEqual({ remoteControl: ["claude"] });
    });
  });
});

describe("what a save did to the pod", () => {
  const v2 = "ghcr.io/harville-labs/hatch/workspace:v2";
  const restarted = { change: "restarted", image: v2, done: false } as const;

  test("a new size may resize in place, a new image always restarts", () => {
    expect(podEffect({ size: "large" })).toBe("resize");
    expect(podEffect({ size: "large", image: v2 })).toBe("restart");
  });

  test("the saved workspace says whether it resized or restarted, and why", () => {
    expect(applied({ ...workspace, size: "large", change: "resized" })).toEqual({
      change: "resized",
      size: "large",
    });
    expect(applied({
      ...workspace,
      image: v2,
      change: "restarted",
      restartReason: "a lower memory limit takes a restart",
    })).toEqual({
      change: "restarted",
      image: v2,
      reason: "a lower memory limit takes a restart",
      done: false,
    });
    expect(applied(workspace)).toBeNull();
  });

  test("a restart finishes only once the workspace runs the saved image", () => {
    expect(
      restartFinished(restarted, { ...workspace, state: "starting", image: v2 }),
    ).toMatchObject({ done: false });
    expect(restartFinished(restarted, { ...workspace, state: "running" })).toMatchObject({
      done: false,
    });
    expect(
      restartFinished(restarted, { ...workspace, state: "running", image: v2 }),
    ).toMatchObject({ done: true });
  });

  test("a finished restart stays finished", () => {
    expect(
      restartFinished({ ...restarted, done: true }, { ...workspace, state: "starting" }),
    ).toMatchObject({ done: true });
  });
});
