import { describe, expect, test } from "vitest";
import {
  baseURLProblem,
  initialPicks,
  offeredModels,
  parseModelIDs,
  samePicks,
  serverNameProblem,
  serverStatus,
} from "./modelServers.ts";
import type { ModelCheck, ModelServer } from "./modelServersApi.ts";

function server(models: string[] = [], name = "lab"): ModelServer {
  return { name, baseURL: "http://vllm:8000/v1", models, key: false };
}

function check(state: ModelCheck["state"], extra: Partial<ModelCheck> = {}): ModelCheck {
  return { server: "lab", state, ...extra };
}

describe("model server fields", () => {
  test("a name is what OpenCode can use as a provider", () => {
    expect(serverNameProblem("vllm-lab")).toBeNull();
    expect(serverNameProblem("")).toBeNull();
    expect(serverNameProblem("Lab")).toMatch(/lowercase/);
    expect(serverNameProblem("lab-")).toMatch(/lowercase/);
    expect(serverNameProblem("opencode")).toMatch(/OpenCode's own/);
  });

  test("a base URL is a whole http URL with no credentials or query", () => {
    expect(baseURLProblem("http://vllm.inference.svc.cluster.local:8000/v1")).toBeNull();
    expect(baseURLProblem("vllm:8000/v1")).toMatch(/http/);
    expect(baseURLProblem("ftp://x/v1")).toMatch(/http/);
    expect(baseURLProblem("http://u:p@x/v1")).toMatch(/API key/);
    expect(baseURLProblem("http://x/v1?key=1")).toMatch(/query/);
  });
});

describe("model server status", () => {
  test("a running check pulses, and each failure says what failed", () => {
    expect(serverStatus(server(), check("checking"))).toEqual({
      label: "checking",
      tone: "info",
      pulse: true,
    });
    expect(serverStatus(server(), check("unreachable")).label).toBe("can't reach");
    expect(serverStatus(server(), check("refused")).label).toBe("key refused");
    expect(serverStatus(server(), check("failed")).tone).toBe("danger");
  });

  test("without a check of its own, a server shows its models or asks for some", () => {
    expect(serverStatus(server(), undefined).label).toBe("pick models");
    expect(serverStatus(server(["a", "b"]), check("unreachable", { server: "other" }))).toEqual({
      label: "2 models",
      tone: "success",
      pulse: false,
    });
    expect(serverStatus(server(["a"]), check("reachable")).label).toBe("1 model");
  });
});

describe("picking models", () => {
  test("the server's list comes first, then saved models it no longer lists", () => {
    expect(
      offeredModels(server(["gone", "b"]), check("reachable", { models: ["a", "b"] })),
    ).toEqual(["a", "b", "gone"]);
    expect(offeredModels(server(["saved"]), check("unreachable"))).toEqual(["saved"]);
  });

  test("saved models start ticked, or a short list starts all ticked", () => {
    expect(initialPicks(server(["b"]), ["a", "b"])).toEqual(["b"]);
    expect(initialPicks(server(), ["a", "b"])).toEqual(["a", "b"]);
    expect(initialPicks(
      server(),
      Array.from({ length: 9 }, (_, i) => `m${i}`),
    )).toEqual([]);
  });

  test("typed model IDs split on commas and whitespace, once each", () => {
    expect(parseModelIDs("qwen3:8b, llama3.1:8b\nqwen3:8b ,")).toEqual(["qwen3:8b", "llama3.1:8b"]);
    expect(samePicks(["a", "b"], ["b", "a"])).toBe(true);
    expect(samePicks(["a"], ["a", "b"])).toBe(false);
  });
});
