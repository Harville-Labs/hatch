<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { Checkbox } from "@sivir-ui/svelte/components/checkbox";
import {
  initialPicks,
  maxServerModels,
  offeredModels,
  parseModelIDs,
  samePicks,
  serverStatus,
} from "../modelServers.ts";
import type { ModelCheck, ModelServer, ModelServerList } from "../modelServersApi.ts";
import { checkModelServer, setServerModels } from "../modelServersApi.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import ProviderCard from "./ProviderCard.svelte";
import TextField from "./TextField.svelte";

let {
  server,
  check,
  onList,
  onRemove,
}: {
  server: ModelServer;
  check: ModelCheck | undefined;
  onList: (list: ModelServerList) => void;
  onRemove: () => void;
} = $props();

const own = $derived(check?.server === server.name ? check : undefined);
const status = $derived(serverStatus(server, check));
const offered = $derived(offeredModels(server, check));
const failed = $derived(own !== undefined && own.state !== "checking" && own.state !== "reachable");

let picks = $state<string[]>([]);
let typed = $state("");
let busy = $state<"" | "save" | "check" | "typed">("");
let error = $state("");

$effect(() => {
  picks = initialPicks(server, offered);
});

const changed = $derived(!samePicks(picks, server.models));

function toggle(model: string, on: boolean) {
  picks = on ? [...picks.filter((m) => m !== model), model] : picks.filter((m) => m !== model);
}

async function run(kind: "save" | "check" | "typed", action: () => Promise<ModelServerList>) {
  busy = kind;
  error = "";
  try {
    onList(await action());
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    busy = "";
  }
}

function saveTyped(event: SubmitEvent) {
  event.preventDefault();
  const models = parseModelIDs(typed);
  if (models.length === 0) return;
  run("typed", () =>
    setServerModels(server.name, [...new Set([...server.models, ...models])]),
  ).then(() => {
    if (!error) typed = "";
  });
}
</script>

<ProviderCard title={server.name} status={status.label} tone={status.tone} pulse={status.pulse}>
  <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
    <dt>Base URL</dt>
    <dd class="truncate font-mono text-foreground" title={server.baseURL}>{server.baseURL}</dd>
    <dt>API key</dt>
    <dd class="font-mono text-foreground">{server.key ? "set, in your credentials" : "none"}</dd>
  </dl>

  {#if own?.state === "checking"}
    <p class="text-xs">
      Asking the server for its models from a workspace, so you see what your workspaces see. This
      takes a few seconds.
    </p>
  {:else if failed && own}
    <ErrorNotice message={own.message ?? "The check failed."} />
  {:else if own?.state === "reachable" && own.message}
    <p class="text-xs">{own.message}</p>
  {/if}

  {#if offered.length > 0}
    <fieldset class="m-0 flex min-w-0 flex-col gap-2 border-0 p-0">
      <legend class="mb-1 text-xs">
        Models OpenCode offers, as <span class="font-mono text-foreground">
          {server.name}/&lt;model&gt;
        </span>
      </legend>
      <div class="flex max-h-64 flex-col gap-1.5 overflow-y-auto">
        {#each offered as model (model)}
          <Checkbox
            checked={picks.includes(model)}
            onCheckedChange={(on) => toggle(model, on)}
            label={model}
            class="min-w-0 font-mono text-xs [&_span]:break-all"
          />
        {/each}
      </div>
      {#if own?.more}
        <p class="text-xs">The server listed {own.more} more. Type their IDs below to add them.</p>
      {/if}
    </fieldset>
  {/if}

  {#if failed || offered.length === 0 || own?.more}
    <form class="m-0 flex min-w-0 flex-col gap-2 sm:flex-row sm:items-end" onsubmit={saveTyped}>
      <div class="min-w-0 flex-1">
        <TextField
          id={`model-ids-${server.name}`}
          bind:value={typed}
          placeholder="Qwen/Qwen3-Coder-30B-A3B-Instruct"
        >
          {#snippet label()}Model IDs{/snippet}
          {#snippet hint()}As the server's /v1/models lists them, separated by commas.{/snippet}
        </TextField>
      </div>
      <Button
        type="submit"
        variant="outline"
        class="self-start sm:mb-5.5 sm:self-auto"
        disabled={parseModelIDs(typed).length === 0}
        loading={busy === "typed"}
        loadingLabel="Saving"
      >
        Add models
      </Button>
    </form>
  {/if}

  <div class="flex flex-wrap items-center justify-between gap-2">
    <span class="text-xs">
      {#if server.models.length === 0 && picks.length > 0}
        Save models to have OpenCode offer {picks.length === 1 ? "it" : "them"} in every workspace.
      {:else if server.models.length === 0}
        No models yet, so OpenCode doesn't list this server.
      {:else if changed}
        {picks.length} of {offered.length} ticked; save to change what OpenCode offers.
      {:else}
        Every workspace's OpenCode offers {server.models.length === 1
          ? "this model"
          : "these models"}.
      {/if}
    </span>
    <div class="flex flex-wrap gap-2">
      {#if offered.length > 0}
        <Button
          size="sm"
          disabled={!changed || picks.length === 0 || picks.length > maxServerModels}
          loading={busy === "save"}
          loadingLabel="Saving"
          onclick={() => run("save", () => setServerModels(server.name, picks))}
        >
          Save models
        </Button>
      {/if}
      <Button
        variant="outline"
        size="sm"
        disabled={own?.state === "checking"}
        loading={busy === "check"}
        loadingLabel="Starting"
        onclick={() => run("check", () => checkModelServer(server.name))}
      >
        Check again
      </Button>
      <Button variant="outline" size="sm" onclick={onRemove}>Remove</Button>
    </div>
  </div>

  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice message={error} />
    {/if}
  </div>
</ProviderCard>
