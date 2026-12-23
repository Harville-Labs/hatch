import { expect, test } from "vitest";
import type { Workspace } from "./api.ts";
import { prepares, preparing, setupStatus } from "./setup.ts";

const base: Workspace = {
  name: "app",
  state: "running",
  image: "img",
  requests: { cpu: "1", memory: "1Gi" },
  limits: { cpu: "1", memory: "1Gi" },
  disk: "20Gi",
  docker: false,
  desktop: false,
  requested: false,
  followsDefault: false,
  ssh: "ssh app",
  repo: "https://github.com/org/app.git",
};

test("a failed clone shows as a danger", () => {
  expect(setupStatus({ ...base, setupStatus: "clone-failed" })).toEqual({
    state: "clone-failed",
    label: "clone failed",
    tone: "danger",
  });
});

test("a status from a stopped workspace or an unknown state shows nothing", () => {
  expect(setupStatus({ ...base, state: "suspended", setupStatus: "ready" })).toBeUndefined();
  expect(setupStatus({ ...base, setupStatus: "pwned" })).toBeUndefined();
});

test("a workspace prepares when it has a repo or a setup command", () => {
  expect(prepares(base)).toBe(true);
  expect(prepares({ ...base, repo: undefined, setup: "make" })).toBe(true);
  expect(prepares({ ...base, repo: undefined })).toBe(false);
});

test("a workspace is preparing until it reports ready or a failure", () => {
  expect(preparing(base)).toBe(true);
  expect(preparing({ ...base, setupStatus: "cloning" })).toBe(true);
  expect(preparing({ ...base, setupStatus: "ready" })).toBe(false);
  expect(preparing({ ...base, setupStatus: "setup-failed" })).toBe(false);
  expect(preparing({ ...base, state: "suspended" })).toBe(false);
});
