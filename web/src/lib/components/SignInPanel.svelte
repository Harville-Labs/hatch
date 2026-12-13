<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { listSignIns, type SignIn, sendSignInCode, signOutOf, startSignIn } from "../api.ts";
import { harnessLabel, signInUrl, sshSignIn } from "../harnesses.ts";
import { remoteControlStatus, signInPending, signInStatus } from "../signins.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import { toneVariant } from "./StateBadge.svelte";
import StepList from "./StepList.svelte";
import TextField from "./TextField.svelte";

const quick = 2000;
const slow = 10000;

let { name, onSignedIn }: { name: string; onSignedIn: () => void } = $props();

let signIns = $state<SignIn[] | null>(null);
let error = $state("");
let busy = $state<Record<string, "start" | "code" | undefined>>({});
let codes = $state<Record<string, string>>({});
let failures = $state<Record<string, string>>({});
let confirmation = $state<Confirmation | null>(null);

async function load() {
	try {
		const next = await listSignIns(name);
		if (signIns && next.some((s) => s.signedIn === "yes" && signIns?.find((old) => old.harness === s.harness)?.signedIn !== "yes")) {
			onSignedIn();
		}
		signIns = next;
		error = "";
	} catch (err) {
		error = err instanceof Error ? err.message : String(err);
	}
}

onMount(() => {
	let timer: ReturnType<typeof setTimeout>;
	let stopped = false;
	const tick = async () => {
		await load();
		if (!stopped) timer = setTimeout(tick, error || (signIns && signInPending(signIns)) ? quick : slow);
	};
	tick();
	return () => {
		stopped = true;
		clearTimeout(timer);
	};
});

function replace(updated: SignIn) {
	signIns = signIns?.map((s) => (s.harness === updated.harness ? updated : s)) ?? [updated];
}

async function act(harness: string, kind: "start" | "code", call: () => Promise<SignIn>) {
	busy[harness] = kind;
	failures[harness] = "";
	try {
		replace(await call());
	} catch (err) {
		failures[harness] = err instanceof Error ? err.message : String(err);
	} finally {
		busy[harness] = undefined;
	}
}

function sendCode(harness: string) {
	const code = (codes[harness] ?? "").trim();
	codes[harness] = "";
	if (code !== "") act(harness, "code", () => sendSignInCode(name, harness, code));
}

function confirmSignOut(signIn: SignIn) {
	const label = harnessLabel(signIn.harness);
	confirmation = {
		title: `Sign out of ${label}?`,
		description: signIn.shared
			? `All your workspaces lose your shared ${label} login, and Remote Control for it stops in each of them within 30 seconds. You can sign in again here.`
			: `${name} loses its ${label} login, and its ${label} Remote Control stops until you sign in again.`,
		action: "Sign out",
		pendingLabel: "Signing out",
		run: async () => replace(await signOutOf(name, signIn.harness)),
	};
}
</script>

<div class="px-5 py-5">
	<p class="max-w-3xl text-sm text-foreground-muted">
		Remote Control starts once its agent is signed in. hatch reads each login from the workspace itself, so a sign-in
		over SSH shows here too. It never shows a code you send back.
	</p>

	{#if error}
		<ErrorNotice class="mt-4" message={error} />
	{/if}

	{#if signIns === null}
		{#if !error}
			<Skeleton class="mt-4 h-24 w-full" />
			<span class="sr-only">Loading sign-ins</span>
		{/if}
	{:else}
		<ul class="mt-4 divide-y divide-border rounded-md border border-border">
			{#each signIns as signIn (signIn.harness)}
				{@const status = signInStatus(signIn)}
				{@const remote = remoteControlStatus(signIn.remoteControl)}
				{@const label = harnessLabel(signIn.harness)}
				{@const pending = signIn.login?.state === "pending" ? signIn.login : undefined}
				{@const url = signInUrl(pending?.url)}
				<li class="flex flex-col gap-3 px-4 py-3.5" aria-label={`${label} sign-in`}>
					<div class="flex flex-wrap items-center gap-x-4 gap-y-2">
						<div class="min-w-0 flex-1">
							<div class="flex flex-wrap items-center gap-2">
								<h4 class="text-sm font-medium">{label}</h4>
								<Badge variant={toneVariant[status.tone]} dot class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {pending ? '[&_[data-badge-dot]]:animate-pulse' : ''}">
									{status.label}
								</Badge>
								<span class="text-xs text-foreground-muted">Remote Control</span>
								<Badge variant={toneVariant[remote.tone]} dot class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100">
									{remote.label}
								</Badge>
							</div>
							<p class="mt-1 text-xs text-foreground-muted">{status.detail}</p>
						</div>
						{#if signIn.web && !pending}
							{#if signIn.signedIn === "yes"}
								<Button variant="outline" size="sm" onclick={() => confirmSignOut(signIn)}>Sign out</Button>
							{:else}
								<Button size="sm" loading={busy[signIn.harness] === "start"} loadingLabel="Starting" onclick={() => act(signIn.harness, "start", () => startSignIn(name, signIn.harness))}>
									{signIn.login?.state === "failed" ? "Sign in again" : "Sign in"}
								</Button>
							{/if}
						{/if}
					</div>

					{#if pending}
						<ol class="flex list-decimal flex-col gap-3 pl-4 text-sm text-foreground-muted marker:text-foreground-muted">
							<li>
								{#if url}
									<span>Open the {label} sign-in page{pending.userCode ? " and enter this code" : ""}.</span>
									<div class="mt-1.5 flex flex-wrap items-center gap-2">
										<Button href={url} target="_blank" rel="noopener noreferrer" variant="outline" size="sm" class="gap-1">
											Open sign-in page<ArrowUpRight class="size-3.5" aria-hidden="true" />
										</Button>
										<CopyButton text={url} label="Copy the link" variant="outline" size="sm">Copy link</CopyButton>
									</div>
									<p class="mt-1.5 truncate font-mono text-xs" title={url}>{url}</p>
								{:else}
									<span>Waiting for {label} to print its sign-in link.</span>
								{/if}
							</li>
							{#if pending.userCode}
								<li>
									<span>Enter the code, then approve the sign-in. This page updates by itself.</span>
									<div class="mt-1.5 flex items-center gap-2">
										<code class="rounded-sm bg-secondary px-2 py-1 font-mono text-base tracking-widest text-foreground">{pending.userCode}</code>
										<CopyButton text={pending.userCode} label="Copy the code" />
									</div>
								</li>
							{:else}
								<li>
									<fieldset aria-label={`${label} sign-in code`} class="m-0 flex min-w-0 flex-col gap-2 border-0 p-0 sm:flex-row sm:items-end">
										<div class="min-w-0 flex-1">
											<TextField
												id={`${name}-${signIn.harness}-code`}
												type="password"
												bind:value={() => codes[signIn.harness] ?? "", (value: string) => (codes[signIn.harness] = value)}
												placeholder="Paste the code"
												onkeydown={(event: KeyboardEvent) => {
													if (event.key !== "Enter") return;
													event.preventDefault();
													sendCode(signIn.harness);
												}}
											>
												{#snippet label()}Code from the sign-in page{/snippet}
											</TextField>
										</div>
										<Button type="button" class="self-start sm:self-auto" onclick={() => sendCode(signIn.harness)} disabled={(codes[signIn.harness] ?? "").trim() === ""} loading={busy[signIn.harness] === "code"} loadingLabel="Checking">
											Send code
										</Button>
									</fieldset>
								</li>
							{/if}
						</ol>
						<div class="flex flex-wrap items-center gap-2 text-xs text-foreground-muted">
							<span>Code expired, or nothing happened?</span>
							<Button variant="ghost" size="sm" loading={busy[signIn.harness] === "start"} loadingLabel="Starting" onclick={() => act(signIn.harness, "start", () => startSignIn(name, signIn.harness))}>
								Start over
							</Button>
						</div>
					{/if}

					{#if failures[signIn.harness]}
						{@const failure = failures[signIn.harness] ?? ""}
						<ErrorNotice message={failure} />
					{/if}

					{#if (signIn.signedIn !== "yes" || !signIn.web) && !pending}
						<details class="text-sm" open={!signIn.web && signIn.signedIn !== "yes"}>
							<summary class="cursor-pointer text-xs text-foreground-muted">
								{signIn.web ? "Or sign in over SSH" : signIn.signedIn === "yes" ? "Pair a device" : "How to sign in"}
							</summary>
							<StepList class="mt-2" steps={sshSignIn(signIn.harness, name)} />
						</details>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
</div>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
