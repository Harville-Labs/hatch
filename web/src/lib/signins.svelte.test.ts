import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { SignIn } from "./api.ts";

const api = vi.hoisted(() => ({ listSignIns: vi.fn(), startSignIn: vi.fn(), pairDevice: vi.fn() }));
vi.mock("./api.ts", () => api);
const reconnectWorkspace = vi.hoisted(() => vi.fn());
vi.mock("./reconnectApi.ts", () => ({ reconnectWorkspace }));

const { WorkspaceSignIns } = await import("./signins.svelte.ts");

const waiting: SignIn = {
  harness: "codex",
  signedIn: "no",
  remoteControl: "waiting-login",
  shared: false,
  web: true,
};
const code: SignIn = {
  ...waiting,
  login: { state: "pending", url: "https://auth.openai.com/codex/device", userCode: "K3V9-Q2XT" },
};
const signedIn: SignIn = {
  ...waiting,
  signedIn: "yes",
  remoteControl: "starting",
  login: { state: "loggedIn" },
};

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

test("a device code leaves the screen within one quick poll of being used, not the slow one", async () => {
  api.listSignIns.mockResolvedValueOnce([waiting]).mockResolvedValue([signedIn]);
  api.startSignIn.mockResolvedValue(code);
  const signIns = new WorkspaceSignIns("dev", () => {});
  const stop = signIns.start();
  await vi.advanceTimersByTimeAsync(0);

  await signIns.signIn("codex");
  expect(signIns.list?.[0]?.login?.userCode).toBe("K3V9-Q2XT");

  await vi.advanceTimersByTimeAsync(2000);
  expect(signIns.list?.[0]?.login?.state).toBe("loggedIn");
  stop();
});

const opencode: SignIn = {
  harness: "opencode",
  signedIn: "yes",
  remoteControl: "connected",
  shared: false,
  web: false,
  pairs: true,
};
const link = {
  url: "https://abc.opentunnel.xyz/auth/connect/Cjh7pairingCode_Bx9-Q",
  expiresIn: 300,
};

test("a pairing link leaves the page when it expires", async () => {
  api.listSignIns.mockResolvedValue([opencode]);
  api.pairDevice.mockResolvedValue(link);
  const signIns = new WorkspaceSignIns("dev", () => {});
  const stop = signIns.start();
  await vi.advanceTimersByTimeAsync(0);

  await signIns.pair("opencode");
  expect(api.pairDevice).toHaveBeenCalledWith("dev", "opencode");
  expect(signIns.pairings.opencode).toEqual(link);

  await vi.advanceTimersByTimeAsync(299_000);
  expect(signIns.pairings.opencode).toEqual(link);
  await vi.advanceTimersByTimeAsync(1_000);
  expect(signIns.pairings.opencode).toBeUndefined();
  stop();
});

test("a pairing link leaves the page when the owner is done or leaves it", async () => {
  api.listSignIns.mockResolvedValue([opencode]);
  api.pairDevice.mockResolvedValue(link);
  const signIns = new WorkspaceSignIns("dev", () => {});
  const stop = signIns.start();
  await vi.advanceTimersByTimeAsync(0);

  await signIns.pair("opencode");
  signIns.clearPairing("opencode");
  expect(signIns.pairings.opencode).toBeUndefined();

  await signIns.pair("opencode");
  stop();
  expect(signIns.pairings.opencode).toBeUndefined();
});

test("a refused pairing shows why and no link", async () => {
  api.listSignIns.mockResolvedValue([opencode]);
  api.pairDevice.mockRejectedValue(
    new Error("OpenCode's relay isn't up yet; try again in a minute"),
  );
  const signIns = new WorkspaceSignIns("dev", () => {});
  const stop = signIns.start();
  await vi.advanceTimersByTimeAsync(0);

  await signIns.pair("opencode");
  expect(signIns.pairings.opencode).toBeUndefined();
  expect(signIns.failures.opencode).toContain("relay isn't up");
  expect(signIns.busy.opencode).toBeUndefined();
  stop();
});

const claude: SignIn = {
  harness: "claude",
  signedIn: "yes",
  remoteControl: "connected",
  shared: false,
  web: true,
};

async function connectedClaude() {
  api.listSignIns.mockReset().mockResolvedValue([claude]);
  const signIns = new WorkspaceSignIns("dev", () => {});
  const stop = signIns.start();
  await vi.advanceTimersByTimeAsync(0);
  return { signIns, stop };
}

test("a reconnect shows the harness starting at once", async () => {
  const { signIns, stop } = await connectedClaude();
  reconnectWorkspace.mockResolvedValue([{ harness: "claude", outcome: "reconnecting" }]);
  api.listSignIns.mockResolvedValue([{ ...claude, remoteControl: "starting" }]);

  expect(await signIns.reconnect("claude")).toBe(false);
  expect(reconnectWorkspace).toHaveBeenLastCalledWith("dev", { harness: "claude", force: false });
  expect(signIns.list?.[0]?.remoteControl).toBe("starting");
  expect(signIns.busy.claude).toBeUndefined();
  stop();
});

test("a working agent is reported, not stopped, until the reconnect is forced", async () => {
  const { signIns, stop } = await connectedClaude();
  reconnectWorkspace.mockResolvedValue([{ harness: "claude", outcome: "busy" }]);
  expect(await signIns.reconnect("claude")).toBe(true);
  expect(signIns.failures.claude).toBe("");

  reconnectWorkspace.mockResolvedValue([{ harness: "claude", outcome: "reconnecting" }]);
  expect(await signIns.reconnect("claude", true)).toBe(false);
  expect(reconnectWorkspace).toHaveBeenLastCalledWith("dev", { harness: "claude", force: true });
  stop();
});

test("a failed reconnect shows why on the harness", async () => {
  const { signIns, stop } = await connectedClaude();
  const message = "claude: its supervisor is still busy starting it";
  reconnectWorkspace.mockResolvedValue([{ harness: "claude", outcome: "failed", message }]);
  expect(await signIns.reconnect("claude")).toBe(false);
  expect(signIns.failures.claude).toBe("its supervisor is still busy starting it.");

  reconnectWorkspace.mockRejectedValue(new Error("its image is too old to reconnect"));
  await signIns.reconnect("claude");
  expect(signIns.failures.claude).toBe("its image is too old to reconnect");
  stop();
});
