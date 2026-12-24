<script lang="ts">
import type { Workspace } from "../api.ts";
import { describeExpiry, describeInUse, describeLimits, describeSince } from "../format.ts";

let {
  workspace,
  now,
  disk = false,
  class: className = "",
}: { workspace: Workspace; now: Date; disk?: boolean; class?: string } = $props();

const specs = $derived([
  describeLimits(workspace),
  ...(workspace.arch ? [workspace.arch] : []),
  ...(disk ? [`${workspace.disk} disk`] : []),
]);
const times = $derived(
  [
    describeSince(workspace, now),
    describeInUse(workspace),
    workspace.expiresAt ? describeExpiry(workspace.expiresAt, now) : null,
  ].filter((t) => t !== null),
);
</script>

<p class="flex flex-wrap gap-x-1.5 text-xs text-foreground-muted {className}">
  <span class="flex flex-wrap gap-x-1.5">
    <span class="font-mono whitespace-nowrap text-foreground">{workspace.size || "custom"}</span>
    {#each specs as part (part)}
      <span class="font-mono whitespace-nowrap">
        <span aria-hidden="true" class="mr-1.5">·</span>{part}
      </span>
    {/each}
  </span>
  {#if times.length > 0}
    <span class="flex basis-full flex-wrap gap-x-1.5 sm:basis-auto">
      <span aria-hidden="true" class="hidden sm:inline">·</span>
      {#each times as part, i (part)}
        <span class="whitespace-nowrap">
          {#if i > 0}<span aria-hidden="true" class="mr-1.5">·</span>{/if}{part}
        </span>
      {/each}
    </span>
  {/if}
</p>
