<script lang="ts">
import Plus from "@lucide/svelte/icons/plus";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { listWorkspaces, type Workspace } from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import WorkspaceRow from "#lib/components/WorkspaceRow.svelte";
import { anyStarting } from "#lib/format.ts";

const app = useApp();

let workspaces = $state<Workspace[] | null>(null);
let error = $state("");

const busy = $derived(
	workspaces !== null &&
		(anyStarting(workspaces) ||
			workspaces.some((w) => Object.values(w.remoteControlStatus ?? {}).includes("starting"))),
);
const claude = $derived(app.logins.flow("claude"));
const linkClaude = $derived(
	claude !== undefined &&
		claude.login.state !== "loggedIn" &&
		(workspaces?.length === 0 ||
			(workspaces ?? []).some((w) => w.remoteControl?.includes("claude"))),
);

async function refresh() {
	try {
		workspaces = await listWorkspaces();
		error = "";
	} catch (err) {
		error = `Couldn't load your workspaces: ${err instanceof Error ? err.message : String(err)}`;
	}
}

onMount(() => {
	refresh();
});

$effect(() => {
	const timer = setInterval(refresh, busy ? 3000 : 15000);
	return () => clearInterval(timer);
});
</script>

<svelte:head><title>Workspaces · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-5xl px-4 pt-8 pb-16 sm:px-6">
	<div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
		<div>
			<h1 class="text-xl font-semibold tracking-tight">Workspaces</h1>
			<p class="mt-0.5 text-sm text-foreground-muted">
				Computers for your agents. Drive one from an agent app with Remote Control, or connect over SSH.
			</p>
		</div>
		{#if workspaces && workspaces.length > 0}
			<Button href="/new" class="self-start sm:self-auto"><Plus aria-hidden="true" />New workspace</Button>
		{/if}
	</div>

	{#if linkClaude}
		<Alert.Root variant="info" class="mt-6">
			<Alert.Description class="text-sm text-foreground">
				Link Claude once and Claude Remote Control signs in on every workspace by itself.
				<a href="/account" class="font-medium underline underline-offset-2">Link it on your Account</a>
			</Alert.Description>
		</Alert.Root>
	{/if}

	<div aria-live="polite" class="empty:hidden">
		{#if error}
			<ErrorNotice class="mt-6" message={error} />
		{/if}
	</div>

	{#if workspaces === null && !error}
		<Skeleton class="mt-6 h-48 w-full" />
		<span class="sr-only">Loading your workspaces</span>
	{:else if workspaces && workspaces.length === 0}
		<Card.Root class="mt-6 items-start gap-0 px-6 py-8">
			<h2 class="text-lg font-semibold tracking-tight">No workspaces yet</h2>
			<p class="mt-1 max-w-xl text-sm text-foreground-muted">
				A workspace is a computer that keeps its home folder while it sleeps. Start one and open it from Claude,
				ChatGPT or T3 Code, or connect your terminal over SSH.
			</p>
			<Button href="/new" class="mt-5"><Plus aria-hidden="true" />New workspace</Button>
		</Card.Root>
	{:else if workspaces}
		<Card.Root class="mt-6 gap-0 overflow-hidden p-0">
			<ul class="divide-y divide-border">
				{#each workspaces as workspace (workspace.name)}
					<WorkspaceRow {workspace} now={app.now} onChanged={refresh} />
				{/each}
			</ul>
		</Card.Root>
	{/if}
</main>
