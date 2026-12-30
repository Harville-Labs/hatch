import {
  listSignIns,
  type Pairing,
  pairDevice,
  retryInstall,
  type SignIn,
  sendSignInCode,
  signOutOf,
  startSignIn,
} from "./api.ts";
import { reason } from "./reconnect.ts";
import { reconnectWorkspace } from "./reconnectApi.ts";
import { signInPending } from "./signins.ts";

const quick = 2000;
const slow = 10000;

export type SignInAction = "start" | "code" | "retry" | "pair" | "reconnect";

export class WorkspaceSignIns {
  list = $state<SignIn[] | null>(null);
  error = $state("");
  busy = $state<Record<string, SignInAction | undefined>>({});
  failures = $state<Record<string, string>>({});
  pairings = $state<Record<string, Pairing | undefined>>({});
  readonly #name: string;
  readonly #expiries: Record<string, ReturnType<typeof setTimeout>> = {};
  readonly #onChange: () => void;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #stopped = false;

  constructor(name: string, onChange: () => void) {
    this.#name = name;
    this.#onChange = onChange;
  }

  start(): () => void {
    this.#tick();
    return () => {
      this.#stopped = true;
      clearTimeout(this.#timer);
      for (const harness of Object.keys(this.#expiries)) this.clearPairing(harness);
    };
  }

  async #tick() {
    await this.#load();
    this.#schedule();
  }

  #schedule() {
    if (this.#stopped) return;
    clearTimeout(this.#timer);
    const fast = this.error !== "" || (this.list !== null && signInPending(this.list));
    this.#timer = setTimeout(() => this.#tick(), fast ? quick : slow);
  }

  signIn(harness: string): Promise<void> {
    return this.#act(harness, "start", async () =>
      this.#replace(await startSignIn(this.#name, harness)),
    );
  }

  sendCode(harness: string, code: string): Promise<void> {
    return this.#act(harness, "code", async () =>
      this.#replace(await sendSignInCode(this.#name, harness, code)),
    );
  }

  retryInstall(harness: string): Promise<void> {
    return this.#act(harness, "retry", async () =>
      this.#replace(await retryInstall(this.#name, harness)),
    );
  }

  /** Reconnects harness, and answers whether it left it alone because its agent works. */
  async reconnect(harness: string, force = false): Promise<boolean> {
    let working = false;
    await this.#act(harness, "reconnect", async () => {
      const [result] = await reconnectWorkspace(this.#name, { harness, force });
      if (result?.outcome === "failed") throw new Error(reason(result.message, harness));
      working = result?.outcome === "busy";
      if (working) return;
      this.clearPairing(harness);
      await this.#load();
    });
    return working;
  }

  async pair(harness: string): Promise<void> {
    this.clearPairing(harness);
    this.busy[harness] = "pair";
    this.failures[harness] = "";
    try {
      const pairing = await pairDevice(this.#name, harness);
      if (this.#stopped) return;
      this.pairings[harness] = pairing;
      this.#expiries[harness] = setTimeout(
        () => this.clearPairing(harness),
        pairing.expiresIn * 1000,
      );
    } catch (err) {
      this.failures[harness] = err instanceof Error ? err.message : String(err);
    } finally {
      this.busy[harness] = undefined;
    }
  }

  clearPairing(harness: string) {
    clearTimeout(this.#expiries[harness]);
    delete this.#expiries[harness];
    this.pairings[harness] = undefined;
  }

  async signOut(harness: string): Promise<void> {
    this.#replace(await signOutOf(this.#name, harness));
  }

  async #load() {
    try {
      const next = await listSignIns(this.#name);
      const changed = this.list !== null && next.some((s) => this.#moved(s));
      this.list = next;
      this.error = "";
      if (changed) this.#onChange();
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err);
    }
  }

  #moved(next: SignIn): boolean {
    const old = this.list?.find((s) => s.harness === next.harness);
    return old?.remoteControl !== next.remoteControl || old?.signedIn !== next.signedIn;
  }

  #replace(updated: SignIn) {
    this.list = this.list?.map((s) => (s.harness === updated.harness ? updated : s)) ?? [updated];
  }

  async #act(harness: string, kind: SignInAction, call: () => Promise<void>) {
    this.busy[harness] = kind;
    this.failures[harness] = "";
    try {
      await call();
    } catch (err) {
      this.failures[harness] = err instanceof Error ? err.message : String(err);
    } finally {
      this.busy[harness] = undefined;
      this.#schedule();
    }
  }
}
