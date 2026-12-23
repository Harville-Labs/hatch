import { setupStates, type Workspace } from "./api.ts";
import type { Tone } from "./format.ts";

type SetupState = (typeof setupStates)[number];

const shown: Record<SetupState, { label: string; tone: Tone }> = {
  cloning: { label: "cloning", tone: "info" },
  "clone-failed": { label: "clone failed", tone: "danger" },
  "setting-up": { label: "running setup", tone: "info" },
  "setup-failed": { label: "setup failed", tone: "danger" },
  ready: { label: "ready", tone: "success" },
};

/** How a running workspace's repo and setup command are going, or undefined when it has none or hasn't said yet. */
export function setupStatus(
  workspace: Workspace,
): { state: SetupState; label: string; tone: Tone } | undefined {
  const state = setupStates.find((known) => known === workspace.setupStatus);
  if (state === undefined || workspace.state !== "running") return undefined;
  return { state, ...shown[state] };
}

export function prepares(workspace: Workspace): boolean {
  return Boolean(workspace.repo || workspace.setup);
}

/** Whether a running workspace is still cloning or setting up, or hasn't said how it goes. */
export function preparing(workspace: Workspace): boolean {
  return (
    prepares(workspace) &&
    workspace.state === "running" &&
    (setupStatus(workspace)?.tone ?? "info") === "info"
  );
}
