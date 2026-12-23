import { getContext, setContext } from "svelte";
import { getSession, type Session } from "./api.ts";
import { Logins } from "./logins.svelte.ts";

export class App {
  session: Session;
  readonly logins = new Logins();
  now = $state(new Date());

  constructor(session: Session) {
    this.session = $state(session);
  }

  async refresh(): Promise<void> {
    const session = await getSession().catch(() => null);
    if (session !== null) this.session = session;
  }

  get remoteControl(): boolean {
    return (this.session.options.remoteControl ?? []).length > 0;
  }
}

const key = Symbol("app");

export function provideApp(holder: { app: App | null }): void {
  setContext(key, holder);
}

export function useApp(): App {
  const app = getContext<{ app: App | null }>(key)?.app;
  if (!app) throw new Error("useApp needs the signed-in layout; render the page inside it.");
  return app;
}
