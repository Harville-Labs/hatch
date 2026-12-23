import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ApiError, type Login, type LoginState } from "./api.ts";
import {
  initialFlow,
  type LoginApi,
  LoginController,
  type LoginFlow,
  pollInterval,
  reduce,
} from "./login.ts";

function login(state: LoginState, extra: Partial<Login> = {}): Login {
  return { harness: "claude", state, updatedAt: "2026-12-12T10:00:00Z", ...extra };
}

const pending = login("pending", { url: "https://claude.ai/oauth/authorize?x=1" });

function fakeApi() {
  return {
    list: vi.fn<LoginApi["list"]>(async () => [pending]),
    start: vi.fn<LoginApi["start"]>(async () => pending),
    sendCode: vi.fn<LoginApi["sendCode"]>(async () => login("loggedIn")),
    end: vi.fn<LoginApi["end"]>(async () => login("none")),
  };
}

function setup(start: Login, api = fakeApi()) {
  const seen: LoginFlow[] = [];
  const controller = new LoginController(start, api, (flow) => seen.push(flow));
  return { api, controller, seen };
}

describe("login transitions", () => {
  test("a sign-in answer that is still pending keeps polling", () => {
    const flow = reduce(reduce(initialFlow(login("none")), { type: "begin", action: "start" }), {
      type: "answered",
      login: pending,
      poll: true,
    });
    expect(flow).toEqual({ login: pending, busy: null, error: "", polling: true });
  });

  test("a settled poll answer stops polling", () => {
    const polling: LoginFlow = { login: pending, busy: null, error: "", polling: true };
    expect(reduce(polling, { type: "polled", login: login("loggedIn") }).polling).toBe(false);
    expect(reduce(polling, { type: "polled", login: login("failed") }).polling).toBe(false);
    expect(reduce(polling, { type: "polled", login: pending }).polling).toBe(true);
  });

  test("a rejected code keeps the login pending and shows the error", () => {
    const polling: LoginFlow = { login: pending, busy: "code", error: "", polling: true };
    expect(reduce(polling, { type: "rejected", message: "That code expired." })).toEqual({
      login: pending,
      busy: null,
      error: "That code expired.",
      polling: true,
    });
  });

  test("signing out never polls", () => {
    const flow = reduce(initialFlow(login("loggedIn")), { type: "begin", action: "end" });
    expect(flow.polling).toBe(false);
  });
});

describe("login controller", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test("sign in polls every two seconds until the login is signed in", async () => {
    const api = fakeApi();
    api.list
      .mockResolvedValueOnce([pending])
      .mockResolvedValueOnce([login("loggedIn")])
      .mockResolvedValue([pending]);
    const { controller } = setup(login("none"), api);

    await controller.start();
    expect(controller.flow.login.state).toBe("pending");
    expect(controller.flow.login.url).toBe(pending.url);

    await vi.advanceTimersByTimeAsync(pollInterval - 1);
    expect(api.list).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(api.list).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(pollInterval);
    expect(controller.flow.login.state).toBe("loggedIn");

    await vi.advanceTimersByTimeAsync(pollInterval * 5);
    expect(api.list).toHaveBeenCalledTimes(2);
  });

  test("linking a forge sends its host and polls until the device code is approved", async () => {
    const device = login("pending", {
      harness: "github",
      url: "https://ghes.example.com/login/device",
      userCode: "4F2A-9C1B",
    });
    const linked = login("loggedIn", {
      harness: "github",
      account: "octo",
      host: "ghes.example.com",
    });
    const api = fakeApi();
    api.start.mockResolvedValue(login("pending", { harness: "github", host: "ghes.example.com" }));
    api.list.mockResolvedValueOnce([device]).mockResolvedValue([linked]);
    const { controller } = setup(login("none", { harness: "github", host: "github.com" }), api);

    await controller.start("ghes.example.com");
    expect(api.start).toHaveBeenCalledWith("github", "ghes.example.com");
    await vi.advanceTimersByTimeAsync(pollInterval);
    expect(controller.flow.login.userCode).toBe("4F2A-9C1B");
    await vi.advanceTimersByTimeAsync(pollInterval);
    expect(controller.flow).toMatchObject({
      login: { state: "loggedIn", account: "octo" },
      polling: false,
    });
  });

  test("a failed login stops polling", async () => {
    const api = fakeApi();
    api.list.mockResolvedValue([login("failed")]);
    const { controller } = setup(login("none"), api);
    await controller.start();
    await vi.advanceTimersByTimeAsync(pollInterval * 4);
    expect(controller.flow.login.state).toBe("failed");
    expect(api.list).toHaveBeenCalledTimes(1);
  });

  test("an accepted code signs in at once and stops polling", async () => {
    const { api, controller } = setup(pending);
    await controller.sendCode("abc#def");
    expect(api.sendCode).toHaveBeenCalledWith("claude", "abc#def");
    expect(controller.flow).toMatchObject({ login: { state: "loggedIn" }, polling: false });
    await vi.advanceTimersByTimeAsync(pollInterval * 3);
    expect(api.list).not.toHaveBeenCalled();
  });

  test("a rejected code shows the server's error and keeps polling", async () => {
    const api = fakeApi();
    api.sendCode.mockRejectedValue(
      new ApiError("The code is wrong or expired. Start the sign-in again.", 400),
    );
    const { controller } = setup(pending, api);
    await controller.sendCode("nope");
    expect(controller.flow).toMatchObject({
      login: { state: "pending" },
      error: "The code is wrong or expired. Start the sign-in again.",
      polling: true,
    });
    await vi.advanceTimersByTimeAsync(pollInterval);
    expect(api.list).toHaveBeenCalledTimes(1);
  });

  test("signing out stops polling and answers none", async () => {
    const { api, controller } = setup(login("none"));
    await controller.start();
    await controller.end();
    expect(api.end).toHaveBeenCalledWith("claude");
    expect(controller.flow).toMatchObject({ login: { state: "none" }, polling: false });
    await vi.advanceTimersByTimeAsync(pollInterval * 3);
    expect(api.list).not.toHaveBeenCalled();
  });

  test("a poll that answers after a newer action is ignored", async () => {
    let answer: (logins: Login[]) => void = () => {};
    const api = fakeApi();
    api.list.mockImplementation(() => new Promise<Login[]>((resolve) => (answer = resolve)));
    const { controller } = setup(login("none"), api);
    await controller.start();
    await vi.advanceTimersByTimeAsync(pollInterval);
    await controller.end();
    answer([pending]);
    await vi.advanceTimersByTimeAsync(0);
    expect(controller.flow.login.state).toBe("none");
  });

  test("a poll that fails is retried", async () => {
    const api = fakeApi();
    api.list
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValue([login("loggedIn")]);
    const { controller } = setup(login("none"), api);
    await controller.start();
    await vi.advanceTimersByTimeAsync(pollInterval * 2);
    expect(controller.flow.login.state).toBe("loggedIn");
  });

  test("dispose stops polling and further updates", async () => {
    const { api, controller, seen } = setup(login("none"));
    await controller.start();
    const updates = seen.length;
    controller.dispose();
    await vi.advanceTimersByTimeAsync(pollInterval * 3);
    expect(api.list).not.toHaveBeenCalled();
    expect(seen).toHaveLength(updates);
  });
});
