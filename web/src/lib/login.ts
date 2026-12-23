import type { Login, LoginState } from "./api.ts";

export const pollInterval = 2000;

export type LoginAction = "start" | "code" | "end";

export type LoginFlow = {
  login: Login;
  busy: LoginAction | null;
  error: string;
  polling: boolean;
};

export type LoginEvent =
  | { type: "begin"; action: LoginAction }
  | { type: "answered"; login: Login; poll: boolean }
  | { type: "rejected"; message: string }
  | { type: "polled"; login: Login };

export function settled(state: LoginState): boolean {
  return state === "loggedIn" || state === "failed";
}

export function initialFlow(login: Login): LoginFlow {
  return { login, busy: null, error: "", polling: false };
}

export function reduce(flow: LoginFlow, event: LoginEvent): LoginFlow {
  switch (event.type) {
    case "begin":
      return { ...flow, busy: event.action, error: "", polling: event.action !== "end" };
    case "answered":
      return {
        login: event.login,
        busy: null,
        error: "",
        polling: event.poll && !settled(event.login.state),
      };
    case "rejected":
      return { ...flow, busy: null, error: event.message };
    case "polled":
      return { ...flow, login: event.login, polling: flow.polling && !settled(event.login.state) };
  }
}

export type LoginApi = {
  list: () => Promise<Login[] | null>;
  start: (harness: string, host?: string) => Promise<Login>;
  sendCode: (harness: string, code: string) => Promise<Login>;
  end: (harness: string) => Promise<Login>;
};

export class LoginController {
  #flow: LoginFlow;
  #generation = 0;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #disposed = false;
  readonly #api: LoginApi;
  readonly #onChange: (flow: LoginFlow) => void;

  constructor(login: Login, api: LoginApi, onChange: (flow: LoginFlow) => void) {
    this.#flow = initialFlow(login);
    this.#api = api;
    this.#onChange = onChange;
  }

  get flow(): LoginFlow {
    return this.#flow;
  }

  start(host?: string): Promise<void> {
    return this.#act("start", () => this.#api.start(this.#flow.login.harness, host), true);
  }

  sendCode(code: string): Promise<void> {
    return this.#act("code", () => this.#api.sendCode(this.#flow.login.harness, code), true);
  }

  end(): Promise<void> {
    return this.#act("end", () => this.#api.end(this.#flow.login.harness), false);
  }

  dispose(): void {
    this.#disposed = true;
    clearTimeout(this.#timer);
    this.#timer = undefined;
  }

  #dispatch(event: LoginEvent) {
    if (this.#disposed) return;
    this.#flow = reduce(this.#flow, event);
    this.#onChange(this.#flow);
    this.#schedule();
  }

  async #act(action: LoginAction, request: () => Promise<Login>, poll: boolean) {
    const generation = ++this.#generation;
    this.#dispatch({ type: "begin", action });
    try {
      const login = await request();
      if (generation === this.#generation) this.#dispatch({ type: "answered", login, poll });
    } catch (err) {
      if (generation === this.#generation) {
        this.#dispatch({
          type: "rejected",
          message: err instanceof Error ? err.message : String(err),
        });
      }
    }
  }

  #schedule() {
    if (!this.#flow.polling || this.#disposed) {
      clearTimeout(this.#timer);
      this.#timer = undefined;
      return;
    }
    if (this.#timer !== undefined) return;
    this.#timer = setTimeout(() => this.#poll(), pollInterval);
  }

  async #poll() {
    this.#timer = undefined;
    const generation = this.#generation;
    const logins = await this.#api.list().catch(() => null);
    const login = logins?.find((l) => l.harness === this.#flow.login.harness);
    if (generation !== this.#generation || this.#flow.busy !== null) {
      this.#schedule();
      return;
    }
    if (login) this.#dispatch({ type: "polled", login });
    else this.#schedule();
  }
}
