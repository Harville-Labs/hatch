<script lang="ts">
import { Badge } from "@sivir-ui/svelte/components/badge";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { ApiError, listTasks, type Task } from "../api.ts";
import { ago } from "../format.ts";
import { poll } from "../poll.ts";
import { resultPreview, taskTone } from "../tasks.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import { toneVariant } from "./StateBadge.svelte";

let { name, running, now }: { name: string; running: boolean; now: Date } = $props();

let tasks = $state<Task[] | null>(null);
let unavailable = $state(false);
let error = $state("");

async function load(workspace: string) {
  try {
    tasks = await listTasks(workspace);
    unavailable = false;
    error = "";
  } catch (err) {
    if (err instanceof ApiError && err.status === 409) {
      unavailable = true;
      error = "";
    } else {
      error = `Couldn't load tasks: ${err instanceof Error ? err.message : String(err)}`;
    }
  }
}

$effect(() => {
  tasks = null;
  unavailable = false;
  error = "";
  if (!running) return;
  const workspace = name;
  load(workspace);
  return poll(() => load(workspace), 10000);
});
</script>

<section id="tasks" aria-labelledby="tasks-heading" class="mt-10 scroll-mt-6">
  <h2 id="tasks-heading" class="text-lg font-semibold tracking-tight">Tasks</h2>
  <p class="mt-0.5 max-w-3xl text-sm text-foreground-muted">
    Coding work an orchestrator handed to an agent here over MCP. A result is the agent's own words.
  </p>

  {#if !running}
    <p class="mt-4 text-sm text-foreground-muted">Its tasks show here while it's running.</p>
  {:else if error}
    <ErrorNotice class="mt-4" message={error} />
  {:else if unavailable}
    <p class="mt-4 text-sm text-foreground-muted">
      No task server is running here, so there are no tasks to show. It gets one when an
      orchestrator starts a task in it.
    </p>
  {:else if tasks === null}
    <Skeleton class="mt-4 h-24 w-full" />
    <span class="sr-only">Loading tasks</span>
  {:else if tasks.length === 0}
    <Card.Root class="mt-4 gap-0 px-5 py-5">
      <p class="text-sm text-foreground-muted">
        No tasks yet. An orchestrator such as a bot with an
        <a href="/account#tokens" class="font-medium text-foreground underline underline-offset-2">
          API token
        </a>
        starts one with the <code class="font-mono text-foreground">start_task</code> MCP tool.
      </p>
    </Card.Root>
  {:else}
    <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
      <ul class="divide-y divide-border" aria-label={`Tasks in ${name}`}>
        {#each tasks as task (task.id)}
          {@const result = resultPreview(task.result)}
          <li class="flex flex-col gap-1.5 px-5 py-3.5">
            <div class="flex min-w-0 items-center gap-2">
              <Badge
                variant={toneVariant[taskTone[task.state]]}
                dot
                class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {task.state ===
                'running'
                  ? '[&_[data-badge-dot]]:animate-pulse'
                  : ''}"
              >
                {task.state}
              </Badge>
              <span class="truncate font-mono text-sm font-medium">{task.harness}</span>
              <span class="ml-auto shrink-0 text-xs text-foreground-muted">
                {ago("Started", task.created, now)}
              </span>
            </div>
            {#if task.repo}
              <p class="truncate font-mono text-xs text-foreground-muted" title={task.repo}>
                {task.repo}
              </p>
            {/if}
            {#if result}
              <p class="text-sm wrap-anywhere text-foreground-muted">{result}</p>
            {/if}
          </li>
        {/each}
      </ul>
    </Card.Root>
  {/if}
</section>
