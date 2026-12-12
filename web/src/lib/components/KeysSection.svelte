<script lang="ts">
import Plus from "@lucide/svelte/icons/plus";
import Trash from "@lucide/svelte/icons/trash-2";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Label } from "@sivir-ui/svelte/components/label";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { Textarea } from "@sivir-ui/svelte/components/textarea";
import * as Tooltip from "@sivir-ui/svelte/components/tooltip";
import { onMount } from "svelte";
import { summarizeKeyLine } from "../account.ts";
import { addKey, listKeys, removeKey, type SshKey } from "../api.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";

let { onKeys }: { onKeys: (keys: SshKey[]) => void } = $props();

let keys = $state<SshKey[] | null>(null);
let loadError = $state("");
let adding = $state(false);
let line = $state("");
let pending = $state(false);
let error = $state("");
let confirmation = $state<Confirmation | null>(null);

const summary = $derived(summarizeKeyLine(line));
const sendable = $derived(summary.kind === "key" || summary.kind === "problem");
const formOpen = $derived(adding || keys?.length === 0);

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

function show(next: SshKey[]) {
	keys = next;
	onKeys(next);
}

onMount(async () => {
	try {
		show(await listKeys());
	} catch (err) {
		loadError = `Couldn't load your SSH keys: ${message(err)}`;
	}
});

async function submit(event: SubmitEvent) {
	event.preventDefault();
	if (!sendable) return;
	pending = true;
	error = "";
	try {
		show(await addKey(line.trim()));
		line = "";
		adding = false;
	} catch (err) {
		error = message(err);
	} finally {
		pending = false;
	}
}

function confirmRemove(key: SshKey) {
	confirmation = {
		title: `Remove ${key.comment || key.type}?`,
		description: `${key.fingerprint} can no longer sign in to your workspaces. SSH sessions already open stay open.`,
		action: "Remove key",
		pendingLabel: "Removing",
		run: async () => show(await removeKey(key.fingerprint)),
	};
}

function cancelAdd() {
	adding = false;
	line = "";
	error = "";
}
</script>

<section id="ssh-keys" aria-labelledby="keys-heading" class="mt-12 scroll-mt-6">
	<div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
		<div>
			<h2 id="keys-heading" class="text-lg font-semibold tracking-tight">SSH keys</h2>
			<p class="mt-0.5 text-sm text-foreground-muted">
				Public keys that can sign in to all your workspaces. Your private key stays on your computer.
			</p>
		</div>
		{#if keys && keys.length > 0 && !adding}
			<Button variant="outline" class="self-start sm:self-auto" onclick={() => (adding = true)}>
				<Plus aria-hidden="true" />Add key
			</Button>
		{/if}
	</div>

	{#if keys === null && !loadError}
		<Skeleton class="mt-4 h-24 w-full" />
		<span class="sr-only">Loading your SSH keys</span>
	{:else if loadError}
		<ErrorNotice class="mt-4" message={loadError} />
	{:else if keys}
		<Card.Root class="mt-4 gap-0 overflow-hidden p-0">
			{#if keys.length > 0}
				<ul class="divide-y divide-border">
					{#each keys as key (key.fingerprint)}
						<li class="flex items-center gap-4 px-5 py-3">
							<div class="min-w-0 flex-1">
								<div class="flex min-w-0 items-baseline gap-2">
									<span class="truncate text-sm font-medium" title={key.comment}>
										{key.comment || "No comment"}
									</span>
									<span class="shrink-0 font-mono text-xs text-foreground-muted">{key.type}</span>
								</div>
								<p class="mt-0.5 truncate font-mono text-xs text-foreground-muted" title={key.fingerprint}>
									{key.fingerprint}
								</p>
							</div>
							<Tooltip.Root>
								<Tooltip.Trigger>
									<Button
										variant="ghost"
										size="icon"
										aria-label={`Remove ${key.comment || key.fingerprint}`}
										class="text-foreground-muted hover:text-error"
										onclick={() => confirmRemove(key)}
									>
										<Trash aria-hidden="true" />
									</Button>
								</Tooltip.Trigger>
								<Tooltip.Content>Remove</Tooltip.Content>
							</Tooltip.Root>
						</li>
					{/each}
				</ul>
			{/if}

			{#if formOpen}
				<form
					onsubmit={submit}
					novalidate
					class="flex flex-col gap-4 px-5 py-5 {keys.length > 0 ? 'border-t border-border' : ''}"
				>
					{#if keys.length === 0}
						<Alert.Root variant="warning">
							<Alert.Title>Add a key first</Alert.Title>
							<Alert.Description class="text-sm text-foreground">
								Your workspaces can't be reached over SSH until hatch has your public key.
							</Alert.Description>
						</Alert.Root>
					{/if}
					<div class="flex min-w-0 flex-col gap-1.5">
						<Label for="key-line">Public key</Label>
						<Textarea
							id="key-line"
							bind:value={line}
							oninput={() => (error = "")}
							rows={3}
							autocomplete="off"
							spellcheck="false"
							placeholder="ssh-ed25519 AAAA… you@laptop"
							aria-describedby="key-line-hint"
							aria-invalid={summary.kind === "problem" || summary.kind === "private"}
							class="border-border-strong font-mono text-sm break-all"
						/>
						<p id="key-line-hint" class="text-xs text-foreground-muted">
							{#if summary.kind === "problem" || summary.kind === "private"}
								<span class="text-error">{summary.message}</span>
							{:else if summary.kind === "key"}
								<span class="font-mono text-foreground">{summary.type}</span>{summary.comment
									? ` · ${summary.comment}`
									: " · no comment"}
							{:else}
								Paste the contents of <code class="font-mono text-foreground">~/.ssh/id_ed25519.pub</code>. No key
								yet? Create one with <code class="font-mono text-foreground">ssh-keygen -t ed25519</code>.
							{/if}
						</p>
					</div>
					<div aria-live="polite" class="empty:hidden">
						{#if error}
							<ErrorNotice message={error} />
						{/if}
					</div>
					<div class="flex justify-end gap-2">
						{#if keys.length > 0}
							<Button type="button" variant="ghost" onclick={cancelAdd}>Cancel</Button>
						{/if}
						<Button type="submit" disabled={!sendable} loading={pending} loadingLabel="Adding">
							Add key
						</Button>
					</div>
				</form>
			{/if}
		</Card.Root>
	{/if}
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
