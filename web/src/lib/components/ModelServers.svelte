<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { baseURLProblem, serverNameProblem } from "../modelServers.ts";
import {
  addModelServer,
  listModelServers,
  type ModelServerList,
  removeModelServer,
} from "../modelServersApi.ts";
import { poll } from "../poll.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import ModelServerCard from "./ModelServerCard.svelte";
import TextField from "./TextField.svelte";

let list = $state<ModelServerList | null>(null);
let loadError = $state("");
let name = $state("");
let baseURL = $state("");
let apiKey = $state("");
let pending = $state(false);
let error = $state("");
let confirmation = $state<Confirmation | null>(null);

const nameProblem = $derived(serverNameProblem(name.trim()));
const urlProblem = $derived(baseURLProblem(baseURL.trim()));
const replacing = $derived(list?.servers.some((s) => s.name === name.trim()) ?? false);
const canAdd = $derived(
  name.trim() !== "" && baseURL.trim() !== "" && nameProblem === null && urlProblem === null,
);
const checking = $derived(list?.check?.state === "checking");

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

async function refresh() {
  try {
    list = await listModelServers();
    loadError = "";
  } catch (err) {
    loadError = `Couldn't load your model servers: ${message(err)}`;
  }
}

onMount(refresh);

$effect(() => {
  if (!checking) return;
  return poll(refresh, 2000);
});

async function add(event: SubmitEvent) {
  event.preventDefault();
  if (!canAdd) return;
  pending = true;
  error = "";
  try {
    list = await addModelServer({ name: name.trim(), baseURL: baseURL.trim(), apiKey });
    name = "";
    baseURL = "";
    apiKey = "";
  } catch (err) {
    error = message(err);
  } finally {
    pending = false;
  }
}

function confirmRemove(removed: string) {
  confirmation = {
    title: `Remove ${removed}?`,
    description: `OpenCode in your workspaces stops offering ${removed}'s models, and hatch deletes its API key. Running OpenCode servers restart to pick up the change.`,
    action: "Remove",
    pendingLabel: "Removing",
    run: async () => {
      list = await removeModelServer(removed);
    },
  };
}
</script>

<section id="model-servers" aria-labelledby="model-servers-heading" class="scroll-mt-6">
  <h2 id="model-servers-heading" class="text-lg font-semibold tracking-tight">Model servers</h2>
  <p class="mt-0.5 max-w-3xl text-sm text-foreground-muted">
    Give OpenCode in every workspace a model you serve yourself with vLLM, llama.cpp, Ollama, LM
    Studio or another OpenAI-compatible server. Remote Control for OpenCode starts once a server has
    a model. A key goes to your credentials; hatch never shows it back.
  </p>

  {#if list === null && !loadError}
    <Skeleton class="mt-4 h-40 w-full" />
    <span class="sr-only">Loading your model servers</span>
  {:else if loadError && list === null}
    <ErrorNotice class="mt-4" message={loadError} />
  {:else if list}
    {#if list.servers.length > 0}
      <div class="mt-4 grid gap-4 md:grid-cols-2">
        {#each list.servers as server (server.name)}
          <ModelServerCard
            {server}
            check={list.check}
            onList={(next) => (list = next)}
            onRemove={() => confirmRemove(server.name)}
          />
        {/each}
      </div>
    {/if}

    <Card.Root class="mt-4 gap-0 px-5 py-5">
      <form
        onsubmit={add}
        novalidate
        aria-label="Add a model server"
        class="m-0 flex flex-col gap-4"
      >
        <div class="grid gap-4 md:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
          <TextField
            id="model-server-name"
            bind:value={name}
            placeholder="vllm-lab"
            aria-invalid={nameProblem !== null}
          >
            {#snippet label()}Name{/snippet}
            {#snippet hint()}{nameProblem ??
                (replacing
                  ? "Replaces the server of this name."
                  : "OpenCode lists its models as name/model.")}{/snippet}
          </TextField>
          <TextField
            id="model-server-url"
            bind:value={baseURL}
            type="url"
            inputmode="url"
            placeholder="http://vllm.inference.svc.cluster.local:8000/v1"
            aria-invalid={urlProblem !== null}
          >
            {#snippet label()}Base URL{/snippet}
            {#snippet hint()}{urlProblem ??
                "The prefix of /v1/models, as workspaces reach it. It usually ends in /v1."}{/snippet}
          </TextField>
        </div>
        <div class="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-end">
          <div class="min-w-0 flex-1">
            <TextField
              id="model-server-key"
              type="password"
              bind:value={apiKey}
              placeholder="Leave empty for a server without one"
            >
              {#snippet label()}API key{/snippet}
              {#snippet hint()}Optional. OpenCode reads it from your credentials, never from its
                config file.{/snippet}
            </TextField>
          </div>
          <Button
            type="submit"
            class="self-start sm:mb-5.5 sm:self-auto"
            disabled={!canAdd}
            loading={pending}
            loadingLabel="Adding"
          >
            {replacing ? "Replace and check" : "Add and check"}
          </Button>
        </div>
        <p class="text-xs text-foreground-muted">
          A server in your cluster or on a private network is reachable only once your administrator
          lists it in
          <code class="font-mono text-foreground">isolation.modelEndpoints</code>. The check tells
          you if it isn't.
        </p>
      </form>
      <div aria-live="polite" class="empty:hidden">
        {#if error}
          <ErrorNotice class="mt-4" message={error} />
        {:else if loadError}
          <ErrorNotice class="mt-4" message={loadError} />
        {/if}
      </div>
    </Card.Root>
  {/if}
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
