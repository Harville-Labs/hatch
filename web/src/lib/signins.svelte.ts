import {
	listSignIns,
	retryInstall,
	type SignIn,
	sendSignInCode,
	signOutOf,
	startSignIn,
} from "./api.ts";
import { signInPending } from "./signins.ts";

const quick = 2000;
const slow = 10000;

export type SignInAction = "start" | "code" | "retry";

export class WorkspaceSignIns {
	list = $state<SignIn[] | null>(null);
	error = $state("");
	busy = $state<Record<string, SignInAction | undefined>>({});
	failures = $state<Record<string, string>>({});
	readonly #name: string;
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
		return this.#act(harness, "start", () => startSignIn(this.#name, harness));
	}

	sendCode(harness: string, code: string): Promise<void> {
		return this.#act(harness, "code", () => sendSignInCode(this.#name, harness, code));
	}

	retryInstall(harness: string): Promise<void> {
		return this.#act(harness, "retry", () => retryInstall(this.#name, harness));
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

	async #act(harness: string, kind: SignInAction, call: () => Promise<SignIn>) {
		this.busy[harness] = kind;
		this.failures[harness] = "";
		try {
			this.#replace(await call());
		} catch (err) {
			this.failures[harness] = err instanceof Error ? err.message : String(err);
		} finally {
			this.busy[harness] = undefined;
			this.#schedule();
		}
	}
}
