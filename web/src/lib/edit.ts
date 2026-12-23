import type { UpdateInput, Workspace } from "./api.ts";

export const defaultImage = "default";

export type EditForm = {
  followDefault: boolean;
  image: string;
  size: string;
  ttl: string;
  remoteControl: string | null;
};

export function editForm(workspace: Workspace): EditForm {
  return {
    followDefault: workspace.followsDefault,
    image: workspace.image,
    size: workspace.size ?? "",
    ttl: "",
    remoteControl: pickedHarness(workspace.remoteControl ?? []),
  };
}

function pickedHarness(current: string[]): string | null {
  if (current.length > 1) return null;
  return current[0] ?? "";
}

function sameSet(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((name) => b.includes(name));
}

export function updateBody(workspace: Workspace, form: EditForm, choices: string[]): UpdateInput {
  const body: UpdateInput = {};
  const image = form.image.trim();
  if (form.followDefault && !workspace.followsDefault) body.image = defaultImage;
  if (
    !form.followDefault &&
    image !== "" &&
    (image !== workspace.image || workspace.followsDefault)
  )
    body.image = image;
  if (form.size !== "" && form.size !== workspace.size) body.size = form.size;
  const ttl = form.ttl.trim();
  if (ttl !== "") body.ttl = ttl;
  if (choices.length > 0 && form.remoteControl !== null) {
    const current = workspace.remoteControl ?? [];
    const chosen = form.remoteControl === "" ? [] : [form.remoteControl];
    if (!sameSet(chosen, current)) body.remoteControl = chosen;
  }
  return body;
}

export type PodEffect = "none" | "resize" | "restart";

export function podEffect(body: UpdateInput): PodEffect {
  if (body.image !== undefined || body.remoteControl !== undefined) return "restart";
  if (body.size !== undefined) return "resize";
  return "none";
}

export type Applied =
  | { change: "resized"; size: string }
  | { change: "restarted"; image: string; reason?: string; done: boolean };

export function applied(saved: Workspace): Applied | null {
  switch (saved.change) {
    case "resized":
      return { change: "resized", size: saved.size ?? "" };
    case "restarted":
      return { change: "restarted", image: saved.image, reason: saved.restartReason, done: false };
    default:
      return null;
  }
}

export function restartFinished(applied: Applied, workspace: Workspace): Applied {
  if (applied.change !== "restarted") return applied;
  return {
    ...applied,
    done: applied.done || (workspace.state === "running" && workspace.image === applied.image),
  };
}

export function pending(applied: Applied | null): boolean {
  return applied?.change === "restarted" && !applied.done;
}
