<script lang="ts">
import Monitor from "@lucide/svelte/icons/monitor";
import Pencil from "@lucide/svelte/icons/pencil";
import ScrollText from "@lucide/svelte/icons/scroll-text";
import Trash from "@lucide/svelte/icons/trash-2";
import X from "@lucide/svelte/icons/x";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Collapsible from "@sivir-ui/svelte/components/collapsible";
import * as Tabs from "@sivir-ui/svelte/components/tabs";
import * as Tooltip from "@sivir-ui/svelte/components/tooltip";
import { untrack } from "svelte";
import { sleepWorkspace, type Workspace, wakeWorkspace } from "../api.ts";
import type { Restart } from "../edit.ts";
import { describeExpiry, describeLimits } from "../format.ts";
import { remoteControlEntries } from "../harnesses.ts";
import ConnectPanel from "./ConnectPanel.svelte";
import DesktopPanel from "./DesktopPanel.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import LogsPanel from "./LogsPanel.svelte";
import SignInPanel from "./SignInPanel.svelte";
import StateBadge, { toneVariant } from "./StateBadge.svelte";

let {
	workspace,
	now,
	restart,
	onDismissRestart,
	signInRequested,
	onSignInShown,
	onChanged,
	onEdit,
	onDelete,
}: {
	workspace: Workspace;
	now: Date;
	restart?: Restart;
	onDismissRestart: () => void;
	signInRequested: boolean;
	onSignInShown: () => void;
	onChanged: () => void;
	onEdit: (workspace: Workspace) => void;
	onDelete: (name: string) => void;
} = $props();

type Panel = "connect" | "logs" | "desktop" | "signin";

let open = $state(false);
let panel = $state<Panel>("connect");
let pending = $state(false);
let error = $state("");

const name = $derived(workspace.name);
const canWake = $derived(workspace.state === "suspended");
const canSleep = $derived(workspace.state === "running" || workspace.state === "starting");
const extras = $derived(
	[workspace.docker && "Docker", workspace.desktop && "Desktop"].filter((x) => x !== false),
);
const remote = $derived(
	remoteControlEntries(workspace.remoteControl, workspace.remoteControlStatus),
);
const codexRemote = $derived(remote.some((entry) => entry.harness === "codex"));

$effect(() => {
	if (!signInRequested || remote.length === 0) return;
	panel = "signin";
	open = true;
	untrack(onSignInShown);
});

function show(next: Panel) {
	open = !(open && panel === next);
	panel = next;
}

async function run(action: (name: string) => Promise<Workspace>) {
	pending = true;
	error = "";
	try {
		await action(workspace.name);
		onChanged();
	} catch (err) {
		error = err instanceof Error ? err.message : String(err);
	} finally {
		pending = false;
	}
}
</script>

<li>
	<Collapsible.Root bind:open>
		<div class="flex flex-col gap-3 px-5 py-3.5 md:flex-row md:items-center md:gap-6">
			<div class="min-w-0 flex-1">
				<div class="flex min-w-0 items-center gap-2">
					<h3 class="truncate font-mono text-base font-medium" title={workspace.name}>
						{workspace.name}
					</h3>
					<StateBadge state={workspace.state} />
					{#each extras as extra (extra)}
						<Badge variant="outline" class="h-5 px-1.5 py-0 text-[11px] text-foreground-muted">{extra}</Badge>
					{/each}
				</div>
				<p class="mt-1 truncate font-mono text-xs text-foreground-muted" title={workspace.image}>
					{workspace.image}
				</p>
				<p class="mt-0.5 text-xs text-foreground-muted">
					<span class="font-mono text-foreground">{workspace.size || "custom"}</span>
					<span class="font-mono"> · {describeLimits(workspace)} · {workspace.disk} disk</span>
					<span> · {describeExpiry(workspace.expiresAt, now)}</span>
				</p>
				{#if restart}
					<div class="mt-1.5 flex items-center gap-2 text-xs" role="status">
						{#if restart.done}
							<span class="text-success">Restarted: now running <span class="font-mono">{restart.image}</span>.</span>
							<Button variant="ghost" size="icon" class="size-5" aria-label="Dismiss" onclick={onDismissRestart}>
								<X aria-hidden="true" />
							</Button>
						{:else}
							<span class="text-foreground-muted">
								Restarting on <span class="font-mono">{restart.image}</span>. Its processes and SSH sessions stopped; the
								home volume is kept.
							</span>
						{/if}
					</div>
				{/if}
				{#if remote.length > 0}
					<div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-foreground-muted">
						<span>Remote Control</span>
						{#each remote as entry (entry.harness)}
							<span class="flex items-center gap-1.5">
								<Badge variant="outline" class="h-5 px-1.5 py-0 text-[11px] text-foreground">{entry.label}</Badge>
								{#if entry.status}
									<Badge
										variant={toneVariant[entry.status.tone]}
										dot
										class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {entry.status.state === 'starting'
											? '[&_[data-badge-dot]]:animate-pulse'
											: ''}"
									>
										{entry.status.label}
									</Badge>
									{#if entry.status.state === "waiting-login"}
										<button
											type="button"
											class="cursor-pointer font-medium text-foreground underline underline-offset-2"
											onclick={() => {
												panel = "signin";
												open = true;
											}}
										>
											Sign in
										</button>
									{/if}
								{/if}
							</span>
						{/each}
						{#if workspace.state === "running" && !remote.some((entry) => entry.status?.state === "waiting-login")}
							<button
								type="button"
								class="cursor-pointer text-foreground-muted underline underline-offset-2 hover:text-foreground"
								onclick={() => show("signin")}
							>
								Sign-ins
							</button>
						{/if}
					</div>
				{/if}
			</div>

			<div class="flex shrink-0 items-center gap-1.5">
				{#if canWake}
					<Button variant="outline" size="sm" loading={pending} loadingLabel="Waking" onclick={() => run(wakeWorkspace)}>
						Wake
					</Button>
				{:else if canSleep}
					<Button variant="outline" size="sm" loading={pending} loadingLabel="Sleeping" onclick={() => run(sleepWorkspace)}>
						Sleep
					</Button>
				{/if}
				<Button
					variant="outline"
					size="sm"
					aria-expanded={open && panel === "connect"}
					onclick={() => show("connect")}
				>
					Connect
				</Button>
				{#if workspace.desktop}
					<Tooltip.Root>
						<Tooltip.Trigger>
							<Button
								variant="ghost"
								size="icon"
								aria-label={`Desktop of ${workspace.name}`}
								class="text-foreground-muted hover:text-foreground"
								aria-expanded={open && panel === "desktop"}
								onclick={() => show("desktop")}
							>
								<Monitor aria-hidden="true" />
							</Button>
						</Tooltip.Trigger>
						<Tooltip.Content>Desktop</Tooltip.Content>
					</Tooltip.Root>
				{/if}
				<Tooltip.Root>
					<Tooltip.Trigger>
						<Button
							variant="ghost"
							size="icon"
							aria-label={`Logs of ${workspace.name}`}
							class="text-foreground-muted hover:text-foreground"
							aria-expanded={open && panel === "logs"}
							onclick={() => show("logs")}
						>
							<ScrollText aria-hidden="true" />
						</Button>
					</Tooltip.Trigger>
					<Tooltip.Content>Logs</Tooltip.Content>
				</Tooltip.Root>
				{#if !workspace.requested}
					<Tooltip.Root>
						<Tooltip.Trigger>
							<Button
								variant="ghost"
								size="icon"
								aria-label={`Edit ${workspace.name}`}
								class="text-foreground-muted hover:text-foreground"
								onclick={() => onEdit(workspace)}
							>
								<Pencil aria-hidden="true" />
							</Button>
						</Tooltip.Trigger>
						<Tooltip.Content>Edit</Tooltip.Content>
					</Tooltip.Root>
				{/if}
				<Tooltip.Root>
					<Tooltip.Trigger>
						<Button
							variant="ghost"
							size="icon"
							aria-label={`Delete ${workspace.name}`}
							class="text-foreground-muted hover:text-error"
							onclick={() => onDelete(workspace.name)}
						>
							<Trash aria-hidden="true" />
						</Button>
					</Tooltip.Trigger>
					<Tooltip.Content>Delete</Tooltip.Content>
				</Tooltip.Root>
			</div>
		</div>

		<div aria-live="polite" class="empty:hidden">
			{#if error}
				<ErrorNotice class="mx-5 mb-3.5" message={error} />
			{/if}
		</div>

		<Collapsible.Content class="text-foreground [&>div]:p-0">
			<Tabs.Root bind:value={panel} variant="ghost" class="border-t border-border bg-background">
				<Tabs.List class="px-5 pt-3">
					<Tabs.Trigger value="connect">Connect</Tabs.Trigger>
					{#if remote.length > 0}
						<Tabs.Trigger value="signin">Sign in</Tabs.Trigger>
					{/if}
					<Tabs.Trigger value="logs">Logs</Tabs.Trigger>
					{#if workspace.desktop}
						<Tabs.Trigger value="desktop">Desktop</Tabs.Trigger>
					{/if}
				</Tabs.List>
				<Tabs.Content value="connect">
					<ConnectPanel {name} codexRemoteControl={codexRemote} />
				</Tabs.Content>
				{#if remote.length > 0}
					<Tabs.Content value="signin">
						{#if open && panel === "signin"}
							<SignInPanel {name} onSignedIn={onChanged} />
						{/if}
					</Tabs.Content>
				{/if}
				<Tabs.Content value="logs">
					{#if open && panel === "logs"}
						<LogsPanel {name} />
					{/if}
				</Tabs.Content>
				{#if workspace.desktop}
					<Tabs.Content value="desktop">
						{#if open && panel === "desktop"}
							<DesktopPanel {name} />
						{/if}
					</Tabs.Content>
				{/if}
			</Tabs.Root>
		</Collapsible.Content>
	</Collapsible.Root>
</li>
