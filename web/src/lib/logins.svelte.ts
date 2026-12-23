import { endLogin, listLogins, sendLoginCode, startLogin } from "./api.ts";
import { type LoginApi, LoginController, type LoginFlow } from "./login.ts";

const api: LoginApi = {
  list: listLogins,
  start: startLogin,
  sendCode: sendLoginCode,
  end: endLogin,
};

export class Logins {
  flows = $state<LoginFlow[] | null>(null);
  settled = $state(false);
  #controllers = new Map<string, LoginController>();
  #disposed = false;

  async load(): Promise<void> {
    const logins = await listLogins().catch(() => null);
    if (this.#disposed) return;
    this.settled = true;
    if (logins === null) return;
    this.flows = logins.map((login) => {
      const controller = new LoginController(login, api, (flow) => this.#update(flow));
      this.#controllers.set(login.harness, controller);
      return controller.flow;
    });
  }

  flow(harness: string): LoginFlow | undefined {
    return this.flows?.find((flow) => flow.login.harness === harness);
  }

  controller(harness: string): LoginController | undefined {
    return this.flows === null ? undefined : this.#controllers.get(harness);
  }

  dispose(): void {
    this.#disposed = true;
    for (const controller of this.#controllers.values()) controller.dispose();
  }

  #update(flow: LoginFlow) {
    this.flows =
      this.flows?.map((old) => (old.login.harness === flow.login.harness ? flow : old)) ?? null;
  }
}
