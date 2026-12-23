import { z } from "zod/mini";
import { amounts, call, quotaReport, signInAgain, states } from "./api.ts";

const fleetWorkspace = z.object({
  name: z.string(),
  owner: z.string(),
  state: z.enum(states),
  image: z.string(),
  size: z.optional(z.string()),
  limits: amounts,
  disk: z.string(),
  gpu: z.optional(z.number()),
  docker: z.boolean(),
  desktop: z.boolean(),
  requested: z.boolean(),
  remoteControl: z.optional(z.array(z.string())),
  remoteControlStatus: z.optional(z.record(z.string(), z.string())),
  createdAt: z.string(),
  changedAt: z.optional(z.string()),
  expiresAt: z.optional(z.string()),
});
const fleetUser = z.object({
  name: z.string(),
  quota: quotaReport,
  keys: z.number(),
  computers: z.number(),
  lastKeyUse: z.optional(z.string()),
  web: z.boolean(),
});
const fleetWorkspaceList = z.object({ workspaces: z.array(fleetWorkspace) });
const fleetUserList = z.object({ users: z.array(fleetUser) });
const operatorAction = z.object({ action: z.string(), workspace: z.string(), owner: z.string() });

export type FleetWorkspace = z.infer<typeof fleetWorkspace>;
export type FleetUser = z.infer<typeof fleetUser>;

function adminPath(name: string, action = ""): string {
  return `/api/admin/workspaces/${encodeURIComponent(name)}${action}`;
}

export async function listFleetWorkspaces(): Promise<FleetWorkspace[]> {
  return (await call(fleetWorkspaceList, "/api/admin/workspaces").catch(signInAgain)).workspaces;
}

export async function listFleetUsers(): Promise<FleetUser[]> {
  return (await call(fleetUserList, "/api/admin/users").catch(signInAgain)).users;
}

export async function operatorSleep(name: string): Promise<void> {
  await call(operatorAction, adminPath(name, "/sleep"), { method: "POST" }).catch(signInAgain);
}

export async function operatorWake(name: string): Promise<void> {
  await call(operatorAction, adminPath(name, "/wake"), { method: "POST" }).catch(signInAgain);
}

export async function operatorDelete(name: string): Promise<void> {
  const query = new URLSearchParams({ confirm: name });
  await call(operatorAction, `${adminPath(name)}?${query}`, { method: "DELETE" }).catch(
    signInAgain,
  );
}
