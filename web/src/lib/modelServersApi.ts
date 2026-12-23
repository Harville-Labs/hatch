import { z } from "zod/mini";
import { call, jsonBody, signInAgain } from "./api.ts";

export const checkStates = [
  "checking",
  "reachable",
  "unreachable",
  "refused",
  "invalid",
  "failed",
] as const;

const modelServer = z.object({
  name: z.string(),
  baseURL: z.string(),
  models: z.array(z.string()),
  key: z.boolean(),
});

const modelCheck = z.object({
  server: z.string(),
  state: z.enum(checkStates),
  models: z.optional(z.array(z.string())),
  more: z.optional(z.number()),
  message: z.optional(z.string()),
});

const modelServerList = z.object({
  servers: z.array(modelServer),
  check: z.optional(modelCheck),
});

export type ModelServer = z.infer<typeof modelServer>;
export type ModelCheck = z.infer<typeof modelCheck>;
export type ModelServerList = z.infer<typeof modelServerList>;
export type ModelServerInput = { name: string; baseURL: string; apiKey: string };

function modelServerPath(name: string, action = ""): string {
  return `/api/model-servers/${encodeURIComponent(name)}${action}`;
}

export function listModelServers(): Promise<ModelServerList> {
  return call(modelServerList, "/api/model-servers").catch(signInAgain);
}

export function addModelServer(input: ModelServerInput): Promise<ModelServerList> {
  return call(modelServerList, "/api/model-servers", jsonBody("POST", input)).catch(signInAgain);
}

export function setServerModels(name: string, models: string[]): Promise<ModelServerList> {
  return call(modelServerList, modelServerPath(name, "/models"), jsonBody("PUT", { models })).catch(
    signInAgain,
  );
}

export function checkModelServer(name: string): Promise<ModelServerList> {
  return call(modelServerList, modelServerPath(name, "/check"), { method: "POST" }).catch(
    signInAgain,
  );
}

export function removeModelServer(name: string): Promise<ModelServerList> {
  return call(modelServerList, modelServerPath(name), { method: "DELETE" }).catch(signInAgain);
}
