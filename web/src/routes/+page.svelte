<script lang="ts">
import Plus from "@lucide/svelte/icons/plus";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { getSession, listWorkspaces, type Session, signOut, type Workspace } from "#lib/api.ts";
import CreateForm from "#lib/components/CreateForm.svelte";
import CredentialsSection from "#lib/components/CredentialsSection.svelte";
import DeleteDialog from "#lib/components/DeleteDialog.svelte";
import EditDialog from "#lib/components/EditDialog.svelte";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import Header from "#lib/components/Header.svelte";
import KeysSection from "#lib/components/KeysSection.svelte";
import LoginsSection from "#lib/components/LoginsSection.svelte";
import QuotaSummary from "#lib/components/QuotaSummary.svelte";
import SignedOut from "#lib/components/SignedOut.svelte";
import WorkspaceRow from "#lib/components/WorkspaceRow.svelte";
import { type Restart, restartFinished } from "#lib/edit.ts";
import { anyStarting, type SignInProblem, signInProblem } from "#lib/format.ts";
import { Logins } from "#lib/logins.svelte.ts";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

type View =
	| { kind: "loading" }
	| { kind: "signedOut"; problem: SignInProblem | null }
	| { kind: "failed"; message: string }
	| { kind: "ready"; session: Session; workspaces: Workspace[] };

let view = $state<View>({ kind: "loading" });
let creating = $state(false);
let deleting = $state<string | null>(null);
let editing = $state<Workspace | null>(null);
let restarts = $state<Record<string, Restart>>({});
let signInShown = $state<string | null>(null);
let logins = $state(new Logins());
let signingOut = $state(false);
let refreshError = $state("");
let now = $state(new Date());
let keyCount = $state<number | null>(null);

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

async function load() {
	const [session, workspaces] = await Promise.all([getSession(), listWorkspaces()]);
	if (session === null) {
		view = { kind: "signedOut", problem: null };
		return;
	}
	view = { kind: "ready", session, workspaces };
	refreshError = "";
	for (const workspace of workspaces) {
		const restart = restarts[workspace.name];
		if (restart !== undefined) restarts[workspace.name] = restartFinished(restart, workspace);
	}
}

async function refresh() {
	try {
		await load();
	} catch (err) {
		refreshError = `Couldn't refresh the list: ${message(err)}`;
	}
}

onMount(async () => {
	const problem = signInProblem(page.url.searchParams);
	if (problem) replaceState("/", {});
	try {
		const session = await getSession();
		if (session === null) {
			view = { kind: "signedOut", problem };
			return;
		}
		const workspaces = await listWorkspaces();
		view = { kind: "ready", session, workspaces };
	} catch (err) {
		view = { kind: "failed", message: message(err) };
	}
});

$effect(() => {
	const restarting = Object.values(restarts).some((restart) => !restart.done);
	if (view.kind !== "ready" || !(restarting || anyStarting(view.workspaces))) return;
	const timer = setInterval(refresh, 3000);
	return () => clearInterval(timer);
});

const loginsPossible = $derived(
	view.kind === "ready" && view.session.options.remoteControl !== undefined,
);

$effect(() => {
	if (!loginsPossible) return;
	const book = new Logins();
	logins = book;
	book.load();
	return () => book.dispose();
});

$effect(() => {
	const timer = setInterval(() => {
		now = new Date();
	}, 30_000);
	return () => clearInterval(timer);
});

async function handleSignOut() {
	signingOut = true;
	try {
		await signOut();
		view = { kind: "signedOut", problem: null };
	} catch (err) {
		refreshError = `Couldn't sign out: ${message(err)}`;
	} finally {
		signingOut = false;
	}
}

function handleCreated(created: Workspace) {
	creating = false;
	if ((created.remoteControl ?? []).length > 0) signInShown = created.name;
	refresh();
}

function handleEdited(restart: { name: string; image: string } | null, remoteControlAdded: boolean) {
	if (remoteControlAdded && editing) signInShown = editing.name;
	editing = null;
	if (restart !== null) restarts[restart.name] = { image: restart.image, done: false };
	refresh();
}

function handleDeleted() {
	deleting = null;
	refresh();
}
</script>

{#if view.kind === "loading"}
	<div aria-busy="true">
		<div class="h-12 border-b border-border"></div>
		<div class="mx-auto max-w-5xl px-4 py-8 sm:px-6">
			<Skeleton class="h-6 w-36" />
			<Skeleton class="mt-6 h-16 w-full" />
			<Skeleton class="mt-6 h-40 w-full" />
		</div>
		<span class="sr-only">Loading your workspaces</span>
	</div>
{:else if view.kind === "signedOut"}
	<SignedOut problem={view.problem} />
{:else if view.kind === "failed"}
	<main class="grid min-h-dvh place-items-center px-4">
		<Card.Root class="w-full max-w-md gap-0 p-7">
			<h1 class="text-xl font-semibold tracking-tight">hatch didn't answer</h1>
			<ErrorNotice class="mt-4" message={view.message} />
			<Button class="mt-6 self-start" onclick={() => window.location.reload()}>Try again</Button>
		</Card.Root>
	</main>
{:else}
	{@const { session, workspaces } = view}
	<Header user={session.user} onSignOut={handleSignOut} {signingOut} />

	<main class="mx-auto max-w-5xl px-4 pt-8 pb-16 sm:px-6">
		<div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
			<div>
				<h1 class="text-xl font-semibold tracking-tight">Workspaces</h1>
				<p class="mt-0.5 text-sm text-foreground-muted">
					SSH hosts for your agents. A sleeping workspace wakes when you connect.
				</p>
			</div>
			{#if workspaces.length > 0 && !creating}
				<Button class="self-start sm:self-auto" onclick={() => (creating = true)}>
					<Plus aria-hidden="true" />New workspace
				</Button>
			{/if}
		</div>

		<div class="mt-6">
			<QuotaSummary quota={session.quota} />
		</div>

		{#if keyCount === 0}
			<Alert.Root variant="warning" class="mt-4">
				<Alert.Description class="text-sm text-foreground">
					Add an SSH key before you connect. Workspaces can't be reached without one.
					<a href="#ssh-keys" class="font-medium underline underline-offset-2">Add a key</a>
				</Alert.Description>
			</Alert.Root>
		{/if}

		<div aria-live="polite" class="empty:hidden">
			{#if refreshError}
				<ErrorNotice class="mt-4" message={refreshError} />
			{/if}
		</div>

		{#if creating || workspaces.length === 0}
			<div class="mt-6">
				{#if workspaces.length === 0}
					<p class="mb-3 text-sm text-foreground-muted">
						You have no workspaces yet. Create one, then open Connect for the SSH settings your agent needs.
					</p>
				{/if}
				<CreateForm
					options={session.options}
					{logins}
					onCreated={handleCreated}
					onCancel={workspaces.length > 0 ? () => (creating = false) : undefined}
				/>
			</div>
		{/if}

		{#if workspaces.length > 0}
			<Card.Root class="mt-6 gap-0 overflow-hidden p-0">
				<ul class="divide-y divide-border">
					{#each workspaces as workspace (workspace.name)}
						<WorkspaceRow
							{workspace}
							{now}
							restart={restarts[workspace.name]}
							onDismissRestart={() => delete restarts[workspace.name]}
							signInRequested={signInShown === workspace.name}
							onSignInShown={() => (signInShown = null)}
							onChanged={refresh}
							onEdit={(chosen) => (editing = chosen)}
							onDelete={(name) => (deleting = name)}
						/>
					{/each}
				</ul>
			</Card.Root>
		{/if}

		<KeysSection onKeys={(keys) => (keyCount = keys.length)} />
		<CredentialsSection />
		<LoginsSection {logins} {now} />
	</main>
	<EditDialog
		workspace={editing}
		options={session.options}
		{logins}
		{now}
		onClose={() => (editing = null)}
		onSaved={handleEdited}
	/>
	<DeleteDialog name={deleting} onClose={() => (deleting = null)} onDeleted={handleDeleted} />
{/if}
