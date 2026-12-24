<script lang="ts">
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import type { FleetWorkspace } from "../adminApi.ts";
import { ago, type Fleet } from "../fleet.svelte.ts";
import { describeLimits } from "../format.ts";
import { remoteControlEntries } from "../harnesses.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import StateBadge, { toneVariant } from "./StateBadge.svelte";

let { fleet, now, onDelete }: { fleet: Fleet; now: Date; onDelete: (name: string) => void } =
  $props();

const header = "px-3 py-2 text-left text-xs font-medium text-foreground-muted first:pl-5 last:pr-5";
const cell = "px-3 py-3 align-top first:pl-5 last:pr-5";

function extras(w: FleetWorkspace): string[] {
  return [w.docker && "Docker", w.desktop && "Desktop", w.requested && "Requested"].filter(
    (x) => x !== false,
  );
}
</script>

{#snippet actions(w: FleetWorkspace)}
  {@const busy = fleet.busy[w.name]}
  <div class="flex items-center justify-end gap-1">
    {#if w.state === "suspended"}
      <Button
        variant="outline"
        size="sm"
        loading={busy === "wake"}
        loadingLabel="Waking"
        disabled={busy !== undefined}
        onclick={() => fleet.act(w.name, "wake")}
      >
        Wake
      </Button>
    {:else if w.state === "running" || w.state === "starting"}
      <Button
        variant="ghost"
        size="sm"
        class="text-foreground-muted"
        loading={busy === "sleep"}
        loadingLabel="Sleeping"
        disabled={busy !== undefined}
        onclick={() => fleet.act(w.name, "sleep")}
      >
        Sleep
      </Button>
    {/if}
    <Button
      variant="ghost"
      size="sm"
      class="text-error hover:text-error"
      disabled={busy !== undefined}
      onclick={() => onDelete(w.name)}
      aria-label={`Delete ${w.owner}'s ${w.name}`}
    >
      Delete
    </Button>
  </div>
{/snippet}

{#snippet remote(w: FleetWorkspace)}
  {@const entries = remoteControlEntries(w.remoteControl, w.remoteControlStatus)}
  {#if entries.length === 0}
    <span class="text-foreground-muted">—</span>
  {:else}
    <ul class="flex flex-wrap gap-x-2 gap-y-1">
      {#each entries as entry (entry.harness)}
        <li class="flex items-center gap-1.5 whitespace-nowrap">
          {entry.label}
          {#if entry.status && w.state !== "suspended"}
            <Badge
              variant={toneVariant[entry.status.tone]}
              dot
              class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100"
            >
              {entry.status.label}
            </Badge>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
{/snippet}

{#snippet failure(w: FleetWorkspace)}
  {#if fleet.failures[w.name]}
    <ErrorNotice message={fleet.failures[w.name] ?? ""} />
  {/if}
{/snippet}

{#if fleet.shownWorkspaces.length === 0}
  <p class="px-5 py-8 text-sm text-foreground-muted">No workspace matches these filters.</p>
{:else}
  <table class="hidden w-full text-sm md:table">
    <thead class="border-b border-border">
      <tr>
        <th scope="col" class={header}>Workspace</th>
        <th scope="col" class={header}>Owner</th>
        <th scope="col" class={header}>State</th>
        <th scope="col" class={header}>Remote Control</th>
        <th scope="col" class={header}>Changed</th>
        <th scope="col" class={header}><span class="sr-only">Actions</span></th>
      </tr>
    </thead>
    <tbody class="divide-y divide-border">
      {#each fleet.shownWorkspaces as w (w.name)}
        <tr class="transition-colors duration-150 hover:bg-background">
          <td class={cell}>
            <div class="flex min-w-0 items-center gap-2">
              <span class="truncate font-mono font-medium" title={w.name}>{w.name}</span>
              {#each extras(w) as extra (extra)}
                <Badge variant="outline" class="h-5 px-1.5 py-0 text-[11px] text-foreground-muted">
                  {extra}
                </Badge>
              {/each}
            </div>
            <p class="mt-0.5 font-mono text-xs text-foreground-muted">
              {w.size || "custom"} · {describeLimits(w)} · {w.disk} disk
            </p>
            <p
              class="mt-0.5 max-w-xs truncate font-mono text-xs text-foreground-muted"
              title={w.image}
            >
              {w.image}
            </p>
            {@render failure(w)}
          </td>
          <td class="{cell} font-mono">{w.owner || "no User"}</td>
          <td class={cell}><StateBadge state={w.state} /></td>
          <td class="{cell} text-xs">{@render remote(w)}</td>
          <td class="{cell} text-xs whitespace-nowrap text-foreground-muted tabular-nums">
            {ago(w.changedAt ?? w.createdAt, now)}
          </td>
          <td class={cell}>{@render actions(w)}</td>
        </tr>
      {/each}
    </tbody>
  </table>

  <ul class="divide-y divide-border md:hidden">
    {#each fleet.shownWorkspaces as w (w.name)}
      <li class="flex flex-col gap-2 px-4 py-3.5">
        <div class="flex min-w-0 items-center gap-2">
          <span class="truncate font-mono font-medium" title={w.name}>{w.name}</span>
          <StateBadge state={w.state} />
          <span class="ml-auto shrink-0 font-mono text-xs text-foreground-muted">
            {w.owner || "no User"}
          </span>
        </div>
        <p class="font-mono text-xs text-foreground-muted">
          {w.size || "custom"} · {describeLimits(w)} · changed
          {ago(w.changedAt ?? w.createdAt, now)}
        </p>
        {#if (w.remoteControl ?? []).length > 0}
          <div class="text-xs">{@render remote(w)}</div>
        {/if}
        {@render failure(w)}
        {@render actions(w)}
      </li>
    {/each}
  </ul>
{/if}
