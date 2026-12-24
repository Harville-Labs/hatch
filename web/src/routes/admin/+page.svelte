<script lang="ts">
import * as Card from "@sivir-ui/svelte/components/card";
import * as Select from "@sivir-ui/svelte/components/select";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { states } from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import DeleteDialog from "#lib/components/DeleteDialog.svelte";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import FleetUsers from "#lib/components/FleetUsers.svelte";
import FleetWorkspaces from "#lib/components/FleetWorkspaces.svelte";
import { Fleet, type StateFilter } from "#lib/fleet.svelte.ts";

const app = useApp();
const fleet = new Fleet();
let deleting = $state<string | null>(null);

const stateOptions: StateFilter[] = ["all", ...states];
const summary = $derived(
  states.filter((s) => fleet.counts[s] > 0).map((s) => `${fleet.counts[s]} ${s}`),
);

onMount(() => {
  if (app.session.operator) fleet.load();
});

$effect(() => {
  if (!app.session.operator) return;
  const timer = setInterval(() => fleet.load(), fleet.starting ? 3000 : 15000);
  return () => clearInterval(timer);
});
</script>

<svelte:head><title>Operator · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-5xl px-4 pt-8 pb-16 sm:px-6">
  <h1 class="text-xl font-semibold tracking-tight">Operator</h1>
  {#if !app.session.operator}
    <Card.Root class="mt-6 items-start gap-0 px-6 py-8">
      <h2 class="text-lg font-semibold tracking-tight">This page is for operators</h2>
      <p class="mt-1 max-w-xl text-sm text-foreground-muted">
        Your User isn't one of the chart's <span class="font-mono">api.operators</span>. Ask whoever
        runs hatch to add it if you need to see every workspace.
      </p>
    </Card.Root>
  {:else}
    <p class="mt-0.5 text-sm text-foreground-muted">
      Every User and workspace on this hatch. Sleep, wake and delete are logged with your name.
    </p>

    <div class="mt-6 flex flex-col gap-3 sm:flex-row sm:items-end">
      <div class="flex flex-col gap-1.5">
        <span id="owner-label" class="text-xs text-foreground-muted">User</span>
        <Select.Root bind:value={fleet.owner}>
          <Select.Trigger
            {...{ "aria-labelledby": "owner-label" }}
            class="w-full font-mono text-sm sm:w-48"
          >
            {fleet.owner || "All users"}
          </Select.Trigger>
          <Select.Content>
            <Select.Item value="" label="All users" class="text-sm">All users</Select.Item>
            {#each fleet.owners as owner (owner)}
              <Select.Item value={owner} label={owner} class="font-mono text-sm">
                {owner}
              </Select.Item>
            {/each}
          </Select.Content>
        </Select.Root>
      </div>
      <div class="flex flex-col gap-1.5">
        <span id="state-label" class="text-xs text-foreground-muted">State</span>
        <Select.Root bind:value={fleet.state}>
          <Select.Trigger
            {...{ "aria-labelledby": "state-label" }}
            class="w-full font-mono text-sm sm:w-40"
          >
            {fleet.state === "all" ? "Any state" : fleet.state}
          </Select.Trigger>
          <Select.Content>
            {#each stateOptions as option (option)}
              <Select.Item
                value={option}
                label={option === "all" ? "Any state" : option}
                class="font-mono text-sm"
              >
                {option === "all" ? "Any state" : option}
              </Select.Item>
            {/each}
          </Select.Content>
        </Select.Root>
      </div>
      {#if summary.length > 0}
        <p class="font-mono text-xs text-foreground-muted tabular-nums sm:ml-auto sm:pb-2.5">
          {summary.join(" · ")}
        </p>
      {/if}
    </div>

    <div aria-live="polite" class="empty:hidden">
      {#if fleet.error}
        <ErrorNotice class="mt-6" message={fleet.error} />
      {/if}
    </div>

    <section aria-labelledby="workspaces-heading" class="mt-8">
      <h2 id="workspaces-heading" class="text-lg font-semibold tracking-tight">Workspaces</h2>
      {#if fleet.workspaces === null && !fleet.error}
        <Skeleton class="mt-4 h-48 w-full" />
        <span class="sr-only">Loading every workspace</span>
      {:else}
        <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
          <FleetWorkspaces {fleet} now={app.now} onDelete={(name) => (deleting = name)} />
        </Card.Root>
      {/if}
    </section>

    <section aria-labelledby="users-heading" class="mt-10">
      <h2 id="users-heading" class="text-lg font-semibold tracking-tight">Users</h2>
      <p class="mt-0.5 text-sm text-foreground-muted">
        What each User's workspaces count against their quota. A sleeping one counts only its disk
        and itself.
      </p>
      {#if fleet.users === null && !fleet.error}
        <Skeleton class="mt-4 h-32 w-full" />
      {:else}
        <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
          <FleetUsers users={fleet.shownUsers} now={app.now} />
        </Card.Root>
      {/if}
    </section>

    <DeleteDialog
      name={deleting}
      remove={(name) => fleet.remove(name)}
      onClose={() => (deleting = null)}
      onDeleted={() => (deleting = null)}
    />
  {/if}
</main>
