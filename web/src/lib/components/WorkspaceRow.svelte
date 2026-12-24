<script lang="ts">
import ChevronRight from "@lucide/svelte/icons/chevron-right";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import { sleepWorkspace, type Workspace, wakeWorkspace } from "../api.ts";
import { remoteControlEntries } from "../harnesses.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import StateBadge, { toneVariant } from "./StateBadge.svelte";
import WorkspaceMeta from "./WorkspaceMeta.svelte";

let { workspace, now, onChanged }: { workspace: Workspace; now: Date; onChanged: () => void } =
  $props();

let pending = $state(false);
let error = $state("");

const href = $derived(`/workspaces/${encodeURIComponent(workspace.name)}`);
const extras = $derived(
  [workspace.docker && "Docker", workspace.desktop && "Desktop"].filter((x) => x !== false),
);
const remote = $derived(
  remoteControlEntries(workspace.remoteControl, workspace.remoteControlStatus),
);
const canWake = $derived(workspace.state === "suspended");
const canSleep = $derived(workspace.state === "running" || workspace.state === "starting");

async function run(action: (name: string) => Promise<Workspace>) {
  pending = true;
  error = "";
  try {
    await action(workspace.name);
    onChanged();
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<li class="group relative transition-colors duration-150 hover:bg-background">
  <div class="flex items-center gap-4 px-5 py-3.5">
    <div class="min-w-0 flex-1">
      <div class="flex min-w-0 items-center gap-2">
        <h3 class="truncate font-mono text-base font-medium">
          <a
            {href}
            class="rounded-sm after:absolute after:inset-0 after:content-['']"
            title={workspace.name}
          >
            {workspace.name}
          </a>
        </h3>
        <StateBadge state={workspace.state} />
        {#each extras as extra (extra)}
          <Badge
            variant="outline"
            class="hidden h-5 px-1.5 py-0 text-[11px] text-foreground-muted sm:inline-flex"
          >
            {extra}
          </Badge>
        {/each}
      </div>
      <WorkspaceMeta class="mt-1" {workspace} {now} />
      {#if remote.length > 0}
        <ul
          class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs"
          aria-label="Remote Control"
        >
          {#each remote as entry (entry.harness)}
            <li class="flex items-center gap-1.5">
              <span>{entry.label}</span>
              {#if entry.status && workspace.state !== "suspended"}
                <Badge
                  variant={toneVariant[entry.status.tone]}
                  dot
                  class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {entry
                    .status.state === 'starting'
                    ? '[&_[data-badge-dot]]:animate-pulse'
                    : ''}"
                >
                  {entry.status.label}
                </Badge>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>

    <div class="relative z-10 flex shrink-0 items-center gap-1">
      {#if canWake}
        <Button
          variant="outline"
          size="sm"
          class="max-sm:h-11"
          loading={pending}
          loadingLabel="Waking"
          onclick={() => run(wakeWorkspace)}
        >
          Wake
        </Button>
      {:else if canSleep}
        <Button
          variant="ghost"
          size="sm"
          class="text-foreground-muted max-sm:h-11"
          loading={pending}
          loadingLabel="Sleeping"
          onclick={() => run(sleepWorkspace)}
        >
          Sleep
        </Button>
      {/if}
      <ChevronRight
        class="size-4 text-foreground-muted transition-transform duration-150 ease-out group-hover:translate-x-0.5 motion-reduce:transition-none"
        aria-hidden="true"
      />
    </div>
  </div>
  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice class="mx-5 mb-3.5" message={error} />
    {/if}
  </div>
</li>
