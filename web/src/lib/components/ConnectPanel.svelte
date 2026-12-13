<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { CodeBlock } from "@sivir-ui/svelte/components/code-block";
import type { Workspace } from "../api.ts";
import { harnesses, sshConfigHint } from "../connect.ts";
import StepList from "./StepList.svelte";

let { workspace }: { workspace: Workspace } = $props();

const guides = $derived(harnesses(workspace.name));
const snippets = $derived([
	...(workspace.sshConfig ? [{ label: "SSH config", lang: "text", code: workspace.sshConfig }] : []),
	{ label: "Command", lang: "bash", code: workspace.ssh },
]);
</script>

<div class="grid gap-6 lg:grid-cols-2">
	<div class="min-w-0">
		<h3 class="text-sm font-medium">By hand</h3>
		<CodeBlock tabs={snippets} class="mt-2 text-sm" />
		{#if workspace.sshConfig}
			<p class="mt-2 text-xs text-foreground-muted">{sshConfigHint}</p>
		{/if}
	</div>

	<div class="min-w-0">
		<h3 class="text-sm font-medium">From an agent app over SSH</h3>
		<ul class="mt-1 divide-y divide-border">
			{#each guides as guide (guide.name)}
				<li class="py-3">
					<div class="flex items-center justify-between gap-3">
						<span class="text-sm font-medium">{guide.name}</span>
						<Button
							href={guide.docs}
							target="_blank"
							rel="noreferrer"
							variant="ghost"
							size="sm"
							class="-my-1 h-6 gap-1 px-2 text-xs text-foreground-muted"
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
