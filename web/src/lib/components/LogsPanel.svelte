<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Select from "@sivir-ui/svelte/components/select";
import { Switch } from "@sivir-ui/svelte/components/switch";
import { onMount } from "svelte";
import { getLogs, type WorkspaceLogs } from "../api.ts";
import ErrorNotice from "./ErrorNotice.svelte";

const followEvery = 5000;

let { name }: { name: string } = $props();

let container = $state("");
let logs = $state<WorkspaceLogs | null>(null);
let pending = $state(false);
let follow = $state(false);
let error = $state("");
let view = $state<HTMLPreElement>();

async function load() {
  pending = true;
  try {
    const atEnd = view === undefined || view.scrollTop + view.clientHeight >= view.scrollHeight - 8;
    logs = await getLogs(name, container);
    container = logs.container;
    error = "";
    if (atEnd) requestAnimationFrame(() => view?.scrollTo({ top: view.scrollHeight }));
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}

onMount(load);

$effect(() => {
  if (!follow) return;
  const timer = setInterval(load, followEvery);
  return () => clearInterval(timer);
});

function pick(next: string) {
  container = next;
  load();
}
</script>

<div class="flex min-w-0 flex-col gap-3 px-5 py-5">
  <p class="text-xs text-foreground-muted">
    The last 500 lines each container of its pod wrote to stdout and stderr. Agents and Remote
    Control write elsewhere: read those over SSH.
  </p>
  <div class="flex flex-wrap items-center gap-3">
    {#if logs && logs.containers.length > 1}
      <Select.Root bind:value={() => container, pick}>
        <Select.Trigger {...{ "aria-label": "Container" }} class="w-40 font-mono text-sm">
          {container}
        </Select.Trigger>
        <Select.Content>
          {#each logs.containers as option (option)}
            <Select.Item value={option} label={option} class="font-mono text-sm">
              {option}
            </Select.Item>
          {/each}
        </Select.Content>
      </Select.Root>
    {/if}
    <div class="ml-auto flex items-center gap-3">
      <Switch bind:checked={follow} label="Follow" />
      <Button variant="outline" size="sm" loading={pending} loadingLabel="Loading" onclick={load}>
        Refresh
      </Button>
    </div>
  </div>

  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice message={error} />
    {/if}
  </div>

  <pre
    bind:this={view}
    role="log"
    aria-label={`Log of the ${container} container of ${name}`}
    class="h-80 overflow-auto rounded-lg border border-border bg-card p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-anywhere text-foreground">{logs?.log ||
      (logs ? "This container hasn't written anything yet." : "")}</pre>
</div>
