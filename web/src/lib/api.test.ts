import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  addKey,
  createWorkspace,
  deleteWorkspace,
  getSession,
  listLogins,
  listWorkspaces,
  removeKey,
  setEnv,
  updateWorkspace,
} from "./api";

type Answer = { status: number; body?: unknown };

const workspace = {
  name: "dev",
  state: "running",
  image: "ghcr.io/harville-labs/hatch/workspace:v0.1.0",
  size: "small",
  requests: { cpu: "500m", memory: "2Gi" },
  limits: { cpu: "1", memory: "2Gi" },
  disk: "10Gi",
  docker: false,
  desktop: false,
  requested: false,
  followsDefault: false,
  ssh: "ssh -p 2222 dev@hatch.example.com",
};

let fetchMock: ReturnType<typeof vi.fn>;
let assign: ReturnType<typeof vi.fn>;

function answer(...answers: Answer[]) {
  for (const a of answers) {
    fetchMock.mockResolvedValueOnce(
      new Response(a.body === undefined ? null : JSON.stringify(a.body), { status: a.status }),
    );
  }
}

function request(n = 0): { url: string; init: RequestInit } {
  const [url, init] = fetchMock.mock.calls[n] as [string, RequestInit];
  return { url, init };
}

beforeEach(() => {
  fetchMock = vi.fn();
  assign = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  vi.stubGlobal("window", { location: { assign } });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("api client", () => {
  it("reports no session on 401 without leaving the page", async () => {
    answer({ status: 401, body: { error: "sign in at /auth/login" } });
    await expect(getSession()).resolves.toBeNull();
    expect(assign).not.toHaveBeenCalled();
  });

  it("sends the browser to sign in when a later call gets 401", async () => {
    answer({ status: 401, body: { error: "sign in at /auth/login" } });
    await expect(listWorkspaces()).rejects.toBeInstanceOf(ApiError);
    expect(assign).toHaveBeenCalledWith("/auth/login");
  });

  it("surfaces the server's error message and status", async () => {
    answer({ status: 400, body: { error: "over quota: workspaces 2 of 2" } });
    const err = await createWorkspace({ name: "x", image: "img" }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).message).toBe("over quota: workspaces 2 of 2");
    expect((err as ApiError).status).toBe(400);
  });

  it("explains an error answer that isn't JSON", async () => {
    fetchMock.mockResolvedValueOnce(new Response("bad gateway", { status: 502 }));
    await expect(listWorkspaces()).rejects.toThrow(/hatch answered 502/);
  });

  it("rejects an answer that doesn't match the contract", async () => {
    answer({ status: 200, body: { workspaces: [{ name: "dev" }] } });
    await expect(listWorkspaces()).rejects.toThrow();
  });

  it("posts a create as JSON with the same-origin cookie", async () => {
    answer({ status: 201, body: workspace });
    await createWorkspace({ name: "dev", image: "img", docker: true });
    const { url, init } = request();
    expect(url).toBe("/api/workspaces");
    expect(init.method).toBe("POST");
    expect(init.credentials).toBe("same-origin");
    expect(new Headers(init.headers).get("Content-Type")).toBe("application/json");
    expect(JSON.parse(init.body as string)).toEqual({ name: "dev", image: "img", docker: true });
  });

  it("patches a workspace by its path and confirms a delete with its name", async () => {
    answer({ status: 200, body: workspace }, { status: 200, body: { deleted: "a b" } });
    await updateWorkspace("dev", { ttl: "0" });
    await deleteWorkspace("a b");
    expect(request(0).url).toBe("/api/workspaces/dev");
    expect(request(0).init.method).toBe("PATCH");
    expect(request(1).url).toBe("/api/workspaces/a%20b?confirm=a+b");
    expect(request(1).init.method).toBe("DELETE");
  });

  it("encodes a key fingerprint, which holds slashes, into the path", async () => {
    answer({ status: 200, body: { keys: [] } });
    await removeKey("SHA256:ab/cd+ef");
    expect(request().url).toBe("/api/keys/SHA256%3Aab%2Fcd%2Bef");
  });

  it("sends a key line and a credential value only in the body", async () => {
    answer({ status: 201, body: { keys: [] } }, { status: 200, body: { names: ["GH_TOKEN"] } });
    await addKey("ssh-ed25519 AAAA laptop");
    await expect(setEnv("GH_TOKEN", "secret-value")).resolves.toEqual(["GH_TOKEN"]);
    expect(JSON.parse(request(0).init.body as string)).toEqual({ key: "ssh-ed25519 AAAA laptop" });
    expect(request(1).url).toBe("/api/env/GH_TOKEN");
    expect(request(1).url).not.toContain("secret-value");
    expect(JSON.parse(request(1).init.body as string)).toEqual({ value: "secret-value" });
  });

  it("treats a server without logins as having none to show", async () => {
    answer({ status: 404, body: { error: "no route GET /api/logins" } });
    await expect(listLogins()).resolves.toBeNull();
    expect(assign).not.toHaveBeenCalled();
  });
});
