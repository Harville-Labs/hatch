<script lang="ts">
import ArrowLeft from "@lucide/svelte/icons/arrow-left";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { onMount } from "svelte";
import { createWorkspace, getWorkspace, listKeys, type SshKey, type Workspace } from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import AddKeyForm from "#lib/components/AddKeyForm.svelte";
import AskAgent from "#lib/components/AskAgent.svelte";
import ConnectPanel from "#lib/components/ConnectPanel.svelte";
import CreateOptions from "#lib/components/CreateOptions.svelte";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import ModeChoice, { type Mode } from "#lib/components/ModeChoice.svelte";
import RemoteControlFields from "#lib/components/RemoteControlFields.svelte";
import RemoteControlPanel from "#lib/components/RemoteControlPanel.svelte";
import StateBadge from "#lib/components/StateBadge.svelte";
import { usableKeys } from "#lib/computers.ts";
import { createBody, createFields } from "#lib/create.ts";
import { remoteControlChoices, remoteControlField } from "#lib/harnesses.ts";
import { poll } from "#lib/poll.ts";

const app = useApp();
const options = app.session.options;
const choices = remoteControlChoices(options.remoteControl);

let mode = $state<Mode>(choices.length > 0 ? "remote" : "ssh");
let fields = $state(createFields(options));
let harness = $state(choices.length === 1 ? (choices[0] ?? "") : "");
let pending = $state(false);
let error = $state("");
let created = $state<Workspace | null>(null);
let keys = $state<SshKey[] | null>(null);

const harnesses = $derived(mode === "remote" ? remoteControlField(choices, harness) : undefined);
const canCreate = $derived(mode === "ssh" || harnesses !== undefined);
const detailPath = $derived(created ? `/workspaces/${encodeURIComponent(created.name)}` : "/");

onMount(() => {
	listKeys()
		.then((list) => (keys = list))
		.catch(() => (keys = null));
});

async function refresh() {
	if (created === null) return;
	created = await getWorkspace(created.name).catch(() => created);
}

$effect(() => {
	if (created === null) return;
	return poll(refresh, 3000);
});

async function submit(event: SubmitEvent) {
	event.preventDefault();
	if (!canCreate) return;
	pending = true;
	error = "";
	try {
		created = await createWorkspace(createBody(fields, harnesses));
		window.scrollTo({ top: 0 });
		refresh();
	} catch (err) {
		error = err instanceof Error ? err.message : String(err);
	} finally {
		pending = false;
	}
}
</script>

<svelte:head><title>New workspace · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-3xl px-4 pt-6 pb-16 sm:px-6">
	<a href="/" class="inline-flex items-center gap-1.5 rounded-sm text-sm text-foreground-muted transition-colors duration-150 hover:text-foreground">
		<ArrowLeft class="size-4" aria-hidden="true" />Workspaces
	</a>

	{#if created}
		<div class="mt-4 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
			<div class="min-w-0">
				<div class="flex min-w-0 items-center gap-2">
					<h1 class="truncate font-mono text-xl font-semibold tracking-tight" title={created.name}>{created.name}</h1>
					<StateBadge state={created.state} />
				</div>
				<p class="mt-1 text-sm text-foreground-muted">
					{(created.remoteControl ?? []).length > 0
						? "Each app connects once it is signed in. This page updates by itself; you can leave it and come back."
						: "It's starting. Add its SSH settings to your computer; the first connection wakes it if it sleeps."}
				</p>
			</div>
			<Button href={detailPath} variant="outline" size="sm" class="shrink-0 self-start">Open workspace page</Button>
		</div>
		{#if (created.remoteControl ?? []).length > 0}
			<div class="mt-6">
				<RemoteControlPanel workspace={created} logins={app.logins} onChanged={refresh} />
			</div>
		{:else}
			<Card.Root class="mt-6 gap-0 px-5 py-5">
				<ConnectPanel workspace={created} />
			</Card.Root>
			{#if keys !== null && usableKeys(keys, app.now) === 0}
				<Card.Root class="mt-6 gap-0 px-5 py-5">
					<h2 class="text-base font-medium">Add your public key</h2>
					<p class="mt-0.5 text-sm text-foreground-muted">If you set it up yourself, hatch needs one before your computer can connect.</p>
					<AddKeyForm class="mt-4" onAdded={(next) => (keys = next)} />
				</Card.Root>
			{/if}
		{/if}
	{:else}
		<h1 class="mt-4 text-xl font-semibold tracking-tight">New workspace</h1>
		<p class="mt-0.5 text-sm text-foreground-muted">How will you use it? You can turn Remote Control on or off later.</p>

		{#if choices.length > 0}
			<div class="mt-6"><ModeChoice bind:mode /></div>
		{/if}

		{#if mode === "ssh"}
			<Card.Root class="mt-6 gap-0 px-5 py-5">
				<h2 class="text-base font-medium">Let your agent set it up</h2>
				<p class="mt-0.5 mb-4 text-sm text-foreground-muted">
					An agent with hatch's MCP server connects your computer and creates workspaces itself.
				</p>
				<AskAgent />
			</Card.Root>
		{/if}

		<form onsubmit={submit} novalidate class="mt-6">
			<Card.Root class="gap-0 p-0">
				<div class="flex flex-col gap-5 px-5 py-5">
					{#if mode === "ssh"}
						<div>
							<h2 class="text-base font-medium">Or create one by hand</h2>
							<p class="mt-0.5 text-sm text-foreground-muted">
								Next you get the SSH settings, and a place to add your public key if hatch has none.
							</p>
						</div>
					{:else}
						<RemoteControlFields id="ws-remote" {choices} bind:value={harness} logins={app.logins} />
					{/if}
					<CreateOptions {options} architectures={app.session.quota.architectures} bind:fields />
				</div>
				<div aria-live="polite" class="px-5 empty:hidden">
					{#if error}
						<ErrorNotice class="mb-5" message={error} />
					{/if}
				</div>
				<div class="flex items-center justify-end gap-3 border-t border-border px-5 py-3">
					{#if !canCreate}
						<span class="text-xs text-foreground-muted">Pick an app.</span>
					{/if}
					<Button type="submit" disabled={!canCreate} loading={pending} loadingLabel="Creating">Create workspace</Button>
				</div>
			</Card.Root>
		</form>
	{/if}
</main>
