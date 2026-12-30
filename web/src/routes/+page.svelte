<script lang="ts">
import Plus from "@lucide/svelte/icons/plus";
import Search from "@lucide/svelte/icons/search";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Input } from "@sivir-ui/svelte/components/input";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import * as ToggleGroup from "@sivir-ui/svelte/components/toggle-group";
import { onMount } from "svelte";
import { listTemplates, listWorkspaces, type Template, type Workspace } from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import TemplatesSection from "#lib/components/TemplatesSection.svelte";
import WorkspaceRow from "#lib/components/WorkspaceRow.svelte";
import {
  countByState,
  filterFrom,
  filterWorkspaces,
  type StateFilter,
  stateFilters,
} from "#lib/filter.ts";
import { anyStarting } from "#lib/format.ts";
import { poll } from "#lib/poll.ts";
import {
  type ReconnectSummary,
  reconnectEach,
  reconnectTargets,
  summarize,
} from "#lib/reconnect.ts";
import { reconnectWorkspace } from "#lib/reconnectApi.ts";

const app = useApp();

let workspaces = $state<Workspace[] | null>(null);
let error = $state("");
let query = $state("");
let stateFilter = $state<StateFilter>("all");
let templates = $state<Template[]>([]);
let reconnecting = $state(false);
let reconnected = $state<ReconnectSummary | null>(null);

const filterable = $derived((workspaces?.length ?? 0) >= filterFrom);
const shown = $derived(
  workspaces === null
    ? []
    : filterable
    ? filterWorkspaces(workspaces, query, stateFilter)
    : workspaces,
);
const counts = $derived(countByState(workspaces ?? []));
const targets = $derived(reconnectTargets(workspaces ?? []));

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
  listTemplates()
    .then((list) => (templates = list))
    .catch(() => (templates = []));
});

$effect(() => poll(refresh, busy ? 3000 : 15000));

async function reconnectAll() {
  reconnecting = true;
  reconnected = null;
  reconnected = summarize(await reconnectEach(
    targets.map((w) => w.name),
    (name) => reconnectWorkspace(name),
  ));
  reconnecting = false;
  refresh();
}

function clearFilter() {
  query = "";
  stateFilter = "all";
}
</script>

<svelte:head><title>Workspaces · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-5xl px-4 pt-8 pb-16 sm:px-6">
  <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h1 class="text-xl font-semibold tracking-tight">Workspaces</h1>
      <p class="mt-0.5 text-sm text-foreground-muted">
        Computers for your agents. Drive one from an agent app with Remote Control, or connect over
        SSH.
      </p>
    </div>
    {#if workspaces && workspaces.length > 0}
      <div class="flex shrink-0 items-center gap-2">
        {#if targets.length > 0}
          <Button
            variant="outline"
            class="max-sm:h-11"
            title="Reconnects Remote Control on all your workspaces, and wakes those that sleep"
            loading={reconnecting}
            loadingLabel="Reconnecting"
            onclick={reconnectAll}
          >
            Reconnect all
          </Button>
        {/if}
        <Button href="/new" class="max-sm:h-11">
          <Plus aria-hidden="true" />New workspace
        </Button>
      </div>
    {/if}
  </div>

  {#if linkClaude}
    <Alert.Root variant="info" class="mt-6">
      <Alert.Description class="text-sm text-foreground">
        Link Claude once and Claude Remote Control signs in on every workspace by itself.
        <a href="/account" class="font-medium underline underline-offset-2">
          Link it on your Account
        </a>
      </Alert.Description>
    </Alert.Root>
  {/if}

  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice class="mt-6" message={error} />
    {/if}
    {#if reconnected}
      <Alert.Root variant={reconnected.failed ? "warning" : "info"} class="mt-6">
        <Alert.Description class="flex flex-col gap-1 text-sm wrap-anywhere text-foreground">
          <p>{reconnected.text}</p>
          {#each reconnected.notes as note (note)}
            <p>{note}</p>
          {/each}
        </Alert.Description>
      </Alert.Root>
    {/if}
  </div>

  {#if workspaces === null && !error}
    <Skeleton class="mt-6 h-48 w-full" />
    <span class="sr-only">Loading your workspaces</span>
  {:else if workspaces && workspaces.length === 0}
    <Card.Root class="mt-6 items-start gap-0 px-6 py-8">
      <h2 class="text-lg font-semibold tracking-tight">No workspaces yet</h2>
      <p class="mt-1 max-w-xl text-sm text-foreground-muted">
        A workspace is a computer that keeps its home folder while it sleeps. Start one and open it
        from an agent app such as Claude, Codex or OpenCode, or connect your terminal over SSH.
      </p>
      <Button href="/new" class="mt-5"><Plus aria-hidden="true" />New workspace</Button>
    </Card.Root>
  {:else if workspaces}
    {#if filterable}
      <div class="mt-6 flex flex-col gap-3 sm:flex-row sm:items-center">
        <div class="relative min-w-0 flex-1 sm:max-w-xs">
          <Search
            class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-foreground-muted"
            aria-hidden="true"
          />
          <Input
            type="search"
            bind:value={query}
            placeholder="Find by name, image or app"
            aria-label="Find a workspace"
            autocomplete="off"
            spellcheck="false"
            class="border-border-strong pl-8 text-sm max-sm:h-11"
          />
        </div>
        <ToggleGroup.Root
          type="single"
          bind:value={
            () => stateFilter, (next) => (stateFilter = (next as StateFilter | undefined) ?? "all")
          }
          {...{ "aria-label": "Show" }}
          class="self-start sm:self-auto"
        >
          {#each stateFilters as filter (filter.value)}
            <ToggleGroup.Item value={filter.value} class="max-sm:h-11">
              {filter.label}<span class="ml-1.5 text-xs text-foreground-muted tabular-nums">
                {counts[filter.value]}
              </span>
            </ToggleGroup.Item>
          {/each}
        </ToggleGroup.Root>
      </div>
    {/if}
    {#if shown.length === 0}
      <Card.Root class="mt-4 items-start gap-0 px-6 py-8">
        <h2 class="text-base font-medium">No workspaces match</h2>
        <p class="mt-1 text-sm text-foreground-muted">
          {query.trim()
            ? `Nothing ${stateFilter === "all" ? "" : `${stateFilter} `}matches “${query.trim()}”.`
            : `None of your workspaces is ${stateFilter}.`}
        </p>
        <Button variant="outline" size="sm" class="mt-4" onclick={clearFilter}>
          Show all workspaces
        </Button>
      </Card.Root>
    {:else}
      <Card.Root class="{filterable ? 'mt-4' : 'mt-6'} gap-0 overflow-hidden p-0">
        <ul class="divide-y divide-border">
          {#each shown as workspace (workspace.name)}
            <WorkspaceRow {workspace} now={app.now} onChanged={refresh} />
          {/each}
        </ul>
      </Card.Root>
    {/if}
  {/if}

  {#if templates.length > 0}
    <TemplatesSection bind:templates />
  {/if}
</main>
