<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { CodeBlock } from "@sivir-ui/svelte/components/code-block";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { getWorkspace, type Workspace } from "../api.ts";
import { codexRemoteControlSteps, harnesses, sshConfigHint } from "../connect.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import StepList from "./StepList.svelte";

let { name, codexRemoteControl = false }: { name: string; codexRemoteControl?: boolean } = $props();

const detail: Promise<Workspace> = $derived(getWorkspace(name));
const guides = $derived(harnesses(name));

function snippets(workspace: Workspace) {
	const command = { label: "Command", lang: "bash", code: workspace.ssh };
	if (!workspace.sshConfig) return [command];
	return [{ label: "SSH config", lang: "text", code: workspace.sshConfig }, command];
}
</script>

<div class="grid gap-6 border-t border-border bg-background px-5 py-5 lg:grid-cols-2">
	<div class="min-w-0">
		<h4 class="text-sm font-medium">Connect over SSH</h4>
		{#await detail}
			<Skeleton class="mt-2 h-36 w-full" />
			<span class="sr-only">Loading connection details</span>
		{:then workspace}
			<CodeBlock tabs={snippets(workspace)} class="mt-2 text-sm" />
			{#if workspace.sshConfig}
				<p class="mt-2 text-xs text-foreground-muted">{sshConfigHint}</p>
			{/if}
		{:catch err}
			<ErrorNotice
				class="mt-2"
				message={`Couldn't load the connection details: ${err instanceof Error ? err.message : String(err)}`}
			/>
		{/await}
	</div>

	<div class="min-w-0">
		{#if codexRemoteControl}
			<h4 id={`${name}-codex-remote`} class="text-sm font-medium">Turn on Codex Remote Control</h4>
			<div class="mt-2 mb-6 rounded-lg border border-border bg-card px-3.5 py-3">
				<StepList steps={codexRemoteControlSteps(name)} />
			</div>
		{/if}
		<h4 class="text-sm font-medium">Use it from your agent</h4>
		<ul class="mt-2 divide-y divide-border rounded-lg border border-border bg-card">
			{#each guides as guide (guide.name)}
				<li class="px-3.5 py-3">
					<div class="flex items-center justify-between gap-3">
						<span class="text-sm font-medium">{guide.name}</span>
						<Button
							href={guide.docs}
							target="_blank"
							rel="noreferrer"
							variant="ghost"
							size="sm"
							class="-my-1 -mr-2 h-6 gap-1 px-2 text-xs text-foreground-muted"
						>
							Guide<ArrowUpRight class="size-3.5" aria-hidden="true" />
						</Button>
					</div>
					<StepList steps={guide.steps} class="mt-1.5" />
				</li>
			{/each}
		</ul>
	</div>
</div>
