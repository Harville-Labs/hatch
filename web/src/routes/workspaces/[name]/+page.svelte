<script lang="ts">
import ArrowLeft from "@lucide/svelte/icons/arrow-left";
import Pencil from "@lucide/svelte/icons/pencil";
import Trash from "@lucide/svelte/icons/trash-2";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import * as Collapsible from "@sivir-ui/svelte/components/collapsible";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import * as Tabs from "@sivir-ui/svelte/components/tabs";
import {
  ApiError,
  getWorkspace,
  listKeys,
  sleepWorkspace,
  type Workspace,
  wakeWorkspace,
} from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import ConnectPanel from "#lib/components/ConnectPanel.svelte";
import DeleteDialog from "#lib/components/DeleteDialog.svelte";
import DesktopPanel from "#lib/components/DesktopPanel.svelte";
import EditDialog from "#lib/components/EditDialog.svelte";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import LogsPanel from "#lib/components/LogsPanel.svelte";
import RemoteControlPanel from "#lib/components/RemoteControlPanel.svelte";
import SetupPanel from "#lib/components/SetupPanel.svelte";
import StateBadge from "#lib/components/StateBadge.svelte";
import TasksSection from "#lib/components/TasksSection.svelte";
import WorkspaceMeta from "#lib/components/WorkspaceMeta.svelte";
import { usableKeys } from "#lib/computers.ts";
import { type Applied, restartFinished, pending as restarting } from "#lib/edit.ts";
import { describeImage } from "#lib/format.ts";
import { poll } from "#lib/poll.ts";
import { prepares, preparing } from "#lib/setup.ts";
import { goto } from "$app/navigation";
import { page } from "$app/state";

const app = useApp();
const name = $derived(page.params.name ?? "");

let workspace = $state<Workspace | null>(null);
let missing = $state("");
let error = $state("");
let pending = $state(false);
let editing = $state<Workspace | null>(null);
let deleting = $state<string | null>(null);
let change = $state<Applied | null>(null);
let keyCount = $state<number | null>(null);
let activity = $state("logs");

const extras = $derived(
  workspace
    ? [workspace.docker && "Docker", workspace.desktop && "Desktop"].filter((x) => x !== false)
    : [],
);
const remote = $derived((workspace?.remoteControl ?? []).length > 0);
const stopped = $derived(workspace?.state === "suspended" || workspace?.state === "expired");
const busy = $derived(
  workspace !== null &&
    (workspace.state === "starting" ||
      Object.values(workspace.remoteControlStatus ?? {}).includes("starting") ||
      preparing(workspace) ||
      restarting(change)),
);

async function refresh() {
  try {
    const next = await getWorkspace(name);
    workspace = next;
    if (change) change = restartFinished(change, next);
    missing = "";
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) missing = err.message;
    else error = `Couldn't refresh: ${err instanceof Error ? err.message : String(err)}`;
  }
}

$effect(() => {
  if (name === "") return;
  workspace = null;
  refresh();
  listKeys()
    .then((keys) => (keyCount = usableKeys(keys, new Date())))
    .catch(() => (keyCount = null));
});

$effect(() => poll(refresh, busy ? 3000 : 10000));

async function run(action: (name: string) => Promise<Workspace>) {
  pending = true;
  error = "";
  try {
    workspace = await action(name);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}

function handleEdited(applied: Applied | null) {
  editing = null;
  change = applied;
  refresh();
}
</script>

<svelte:head><title>{name} · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-5xl px-4 pt-6 pb-16 sm:px-6">
  <a
    href="/"
    class="inline-flex items-center gap-1.5 rounded-sm text-sm text-foreground-muted transition-colors duration-150 hover:text-foreground"
  >
    <ArrowLeft class="size-4" aria-hidden="true" />Workspaces
  </a>

  {#if missing}
    <Card.Root class="mt-6 items-start gap-0 px-6 py-8">
      <h1 class="text-lg font-semibold tracking-tight">
        No workspace named <span class="font-mono">{name}</span>
      </h1>
      <p class="mt-1 text-sm text-foreground-muted">{missing}</p>
      <Button href="/" variant="outline" class="mt-5">See your workspaces</Button>
    </Card.Root>
  {:else if workspace === null}
    <Skeleton class="mt-4 h-8 w-48" />
    <Skeleton class="mt-6 h-48 w-full" />
    <span class="sr-only">Loading {name}</span>
  {:else}
    <div class="mt-4 flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
      <div class="min-w-0">
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <h1 class="truncate font-mono text-xl font-semibold tracking-tight">{workspace.name}</h1>
          <StateBadge state={workspace.state} />
          {#each extras as extra (extra)}
            <Badge variant="outline" class="h-5 px-1.5 py-0 text-[11px] text-foreground-muted">
              {extra}
            </Badge>
          {/each}
        </div>
        <p class="mt-1 truncate font-mono text-xs text-foreground-muted" title={workspace.image}>
          {workspace.image}
        </p>
        <p
          class="mt-0.5 text-xs {workspace.updatePending
            ? 'text-foreground'
            : 'text-foreground-muted'}"
        >
          {describeImage(workspace)}
        </p>
        <WorkspaceMeta class="mt-0.5" {workspace} now={app.now} disk />
      </div>
      <div class="flex shrink-0 items-center gap-1.5">
        {#if workspace.state === "suspended"}
          <Button
            class="max-sm:h-11"
            loading={pending}
            loadingLabel="Waking"
            onclick={() => run(wakeWorkspace)}
          >
            Wake
          </Button>
        {:else if workspace.state === "running" || workspace.state === "starting"}
          <Button
            variant="outline"
            size="sm"
            class="max-sm:h-11"
            loading={pending}
            loadingLabel="Sleeping"
            onclick={() => run(sleepWorkspace)}
          >
            Sleep
          </Button>
        {/if}
        {#if !workspace.requested}
          <Button
            variant="outline"
            size="sm"
            class="max-sm:h-11"
            onclick={() => (editing = workspace)}
          >
            <Pencil aria-hidden="true" />Edit
          </Button>
        {/if}
        <Button
          variant="ghost"
          size="icon"
          aria-label={`Delete ${workspace.name}`}
          class="text-foreground-muted hover:text-error max-sm:size-11"
          onclick={() => (deleting = workspace?.name ?? null)}
        >
          <Trash aria-hidden="true" />
        </Button>
      </div>
    </div>

    <div aria-live="polite" class="empty:hidden">
      {#if change?.change === "resized"}
        <p class="mt-3 text-xs text-success" role="status">
          Resized in place to {change.size}. Its processes and SSH sessions kept running.
        </p>
      {:else if change?.change === "restarted"}
        <p
          class="mt-3 text-xs {change.done ? 'text-success' : 'text-foreground-muted'}"
          role="status"
        >
          {change.done
            ? `Restarted: now running ${change.image}.`
            : `Restarting on ${change.image}. Its processes and SSH sessions stopped; the home volume is kept.`}
          {#if change.reason}It couldn't resize in place: {change.reason}.{/if}
        </p>
      {/if}
      {#if error}
        <ErrorNotice class="mt-4" message={error} />
      {/if}
    </div>

    {#if prepares(workspace)}
      <section aria-labelledby="setup-heading" class="mt-10">
        <h2 id="setup-heading" class="text-lg font-semibold tracking-tight">
          Repository and setup
        </h2>
        <p class="mt-0.5 text-sm text-foreground-muted">
          Prepared when it first starts, and again on a later start until it succeeds.
        </p>
        <SetupPanel {workspace} />
      </section>
    {/if}

    <section aria-labelledby="remote-heading" class="mt-10">
      <h2 id="remote-heading" class="text-lg font-semibold tracking-tight">Remote Control</h2>
      {#if remote}
        <p class="mt-0.5 mb-4 text-sm text-foreground-muted">
          Each app below drives this workspace once it is signed in and connected.
        </p>
        <RemoteControlPanel {workspace} logins={app.logins} onChanged={refresh} />
      {:else}
        <p class="mt-0.5 text-sm text-foreground-muted">
          Off. {#if app.remoteControl && !workspace.requested}<button
              type="button"
              class="cursor-pointer font-medium text-foreground underline underline-offset-2"
              onclick={() => (editing = workspace)}
            >
              Turn it on
            </button> to drive this workspace from an agent app such as Claude, Codex or OpenCode.{/if}
        </p>
      {/if}
    </section>

    <section aria-labelledby="ssh-heading" class="mt-10">
      <h2 id="ssh-heading" class="text-lg font-semibold tracking-tight">Connect over SSH</h2>
      {#if keyCount === 0}
        <Alert.Root variant="warning" class="mt-4">
          <Alert.Description class="text-sm text-foreground">
            hatch has no working key of yours yet.
            <a href="/account#computers" class="font-medium underline underline-offset-2">
              Connect a computer
            </a>
          </Alert.Description>
        </Alert.Root>
      {/if}
      {#if remote}
        <p class="mt-0.5 text-sm text-foreground-muted">
          Optional for a Remote Control workspace: reach the same machine from a terminal or an
          editor.
        </p>
        <Card.Root class="mt-4 gap-0 px-5 py-3">
          <Collapsible.Root>
            <Collapsible.Trigger class="hover:no-underline">
              <span class="font-medium text-foreground">SSH settings</span>
              <span class="min-w-0 truncate font-mono text-xs font-normal text-foreground-muted">
                {workspace.ssh}
              </span>
            </Collapsible.Trigger>
            <Collapsible.Content class="[&>div]:p-0">
              <div class="pt-4 pb-2"><ConnectPanel {workspace} /></div>
            </Collapsible.Content>
          </Collapsible.Root>
        </Card.Root>
      {:else}
        <Card.Root class="mt-4 gap-0 px-5 py-5">
          <ConnectPanel {workspace} />
        </Card.Root>
      {/if}
    </section>

    <TasksSection {name} running={workspace.state === "running"} now={app.now} />

    <section id="logs" aria-labelledby="activity-heading" class="mt-10 scroll-mt-6">
      <h2 id="activity-heading" class="text-lg font-semibold tracking-tight">
        {workspace.desktop && !stopped ? "Logs and desktop" : "Logs"}
      </h2>
      <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
        {#if stopped}
          <p class="px-5 py-5 text-sm text-foreground-muted">
            {workspace.state === "expired"
              ? "It reached its stop time, so its pod and logs are gone."
              : `It's asleep, so its pod and logs are gone. Wake it and they start again.`}
          </p>
        {:else if workspace.desktop}
          <Tabs.Root bind:value={activity} variant="ghost">
            <Tabs.List class="px-5 pt-3">
              <Tabs.Trigger value="logs">Logs</Tabs.Trigger>
              <Tabs.Trigger value="desktop">Desktop</Tabs.Trigger>
            </Tabs.List>
            <Tabs.Content value="logs">
              {#if activity === "logs"}<LogsPanel {name} />{/if}
            </Tabs.Content>
            <Tabs.Content value="desktop">
              {#if activity === "desktop"}<DesktopPanel {name} />{/if}
            </Tabs.Content>
          </Tabs.Root>
        {:else}
          <LogsPanel {name} />
        {/if}
      </Card.Root>
    </section>

    <EditDialog
      workspace={editing}
      options={app.session.options}
      logins={app.logins}
      now={app.now}
      onClose={() => (editing = null)}
      onSaved={handleEdited}
    />
    <DeleteDialog name={deleting} onClose={() => (deleting = null)} onDeleted={() => goto("/")} />
  {/if}
</main>
