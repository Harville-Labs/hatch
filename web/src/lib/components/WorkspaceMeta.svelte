<script lang="ts">
import type { Workspace } from "../api.ts";
import { describeExpiry, describeLimits } from "../format.ts";

let {
	workspace,
	now,
	disk = false,
	class: className = "",
}: { workspace: Workspace; now: Date; disk?: boolean; class?: string } = $props();

const parts = $derived([
	describeLimits(workspace),
	...(disk ? [`${workspace.disk} disk`] : []),
]);
</script>

<p class="flex flex-wrap gap-x-1.5 text-xs text-foreground-muted {className}">
	<span class="font-mono whitespace-nowrap text-foreground">{workspace.size || "custom"}</span>
	{#each parts as part (part)}
		<span class="font-mono whitespace-nowrap" aria-hidden="true">·</span>
		<span class="font-mono whitespace-nowrap">{part}</span>
	{/each}
	<span class="whitespace-nowrap" aria-hidden="true">·</span>
	<span class="whitespace-nowrap">{describeExpiry(workspace.expiresAt, now)}</span>
</p>
