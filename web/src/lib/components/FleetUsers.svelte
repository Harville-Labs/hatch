<script lang="ts">
import type { FleetUser } from "../adminApi.ts";
import { ago } from "../fleet.svelte.ts";
import { quotaRows } from "../format.ts";

let { users, now }: { users: FleetUser[]; now: Date } = $props();

const header = "px-3 py-2 text-left text-xs font-medium text-foreground-muted first:pl-5 last:pr-5";
const cell = "px-3 py-3 align-top first:pl-5 last:pr-5";
const labels = ["Workspaces", "CPU", "Memory", "Disk"];
</script>

{#snippet usage(user: FleetUser, label: string)}
  {@const row = quotaRows(user.quota).find((r) => r.label === label)}
  {#if row}
    <span class="font-mono tabular-nums {row.fraction >= 1 ? 'text-error' : ''}">
      {row.used}
    </span><span class="font-mono text-foreground-muted tabular-nums">{` / ${row.limit}`}</span>
  {/if}
{/snippet}

{#if users.length === 0}
  <p class="px-5 py-8 text-sm text-foreground-muted">No User matches this filter.</p>
{:else}
  <div class="overflow-x-auto">
    <table class="w-full min-w-xl text-sm">
      <thead class="border-b border-border">
        <tr>
          <th scope="col" class={header}>User</th>
          {#each labels as label (label)}
            <th scope="col" class={header}>{label}</th>
          {/each}
          <th scope="col" class={header}>Keys</th>
          <th scope="col" class={header}>Computers</th>
          <th scope="col" class={header}>Last key use</th>
        </tr>
      </thead>
      <tbody class="divide-y divide-border">
        {#each users as user (user.name)}
          <tr class="transition-colors duration-150 hover:bg-background">
            <th scope="row" class="{cell} text-left font-normal">
              <span class="font-mono font-medium">{user.name}</span>
              <span class="block text-xs whitespace-nowrap text-foreground-muted">
                {user.web ? "Web and SSH" : "SSH only"}
              </span>
            </th>
            {#each labels as label (label)}
              <td class="{cell} whitespace-nowrap">{@render usage(user, label)}</td>
            {/each}
            <td class="{cell} font-mono tabular-nums">{user.keys}</td>
            <td class="{cell} font-mono tabular-nums">{user.computers}</td>
            <td class="{cell} text-xs whitespace-nowrap text-foreground-muted">
              {ago(user.lastKeyUse, now)}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}
