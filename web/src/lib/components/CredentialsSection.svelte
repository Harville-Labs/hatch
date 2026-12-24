<script lang="ts">
import Trash from "@lucide/svelte/icons/trash-2";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import * as Tooltip from "@sivir-ui/svelte/components/tooltip";
import { onMount } from "svelte";
import { envNameProblem, quickPicks } from "../account.ts";
import { clearEnv, listEnv, setEnv } from "../api.ts";
import { segments } from "../connect.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import TextField from "./TextField.svelte";

let names = $state<string[] | null>(null);
let loadError = $state("");
let name = $state("");
let value = $state("");
let pending = $state(false);
let error = $state("");
let saved = $state("");
let confirmation = $state<Confirmation | null>(null);

const trimmedName = $derived(name.trim());
const nameProblem = $derived(envNameProblem(trimmedName));
const pick = $derived(quickPicks.find((p) => p.name === trimmedName));
const replacing = $derived(names?.includes(trimmedName) ?? false);
const canSave = $derived(trimmedName !== "" && nameProblem === null && value !== "");

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

onMount(async () => {
  try {
    names = await listEnv();
  } catch (err) {
    loadError = `Couldn't load your credentials: ${message(err)}`;
  }
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!canSave) return;
  pending = true;
  error = "";
  saved = "";
  try {
    names = await setEnv(trimmedName, value);
    saved = trimmedName;
    name = "";
    value = "";
  } catch (err) {
    error = message(err);
  } finally {
    pending = false;
  }
}

function choose(picked: string) {
  name = picked;
  saved = "";
  document.getElementById("env-value")?.focus();
}

function confirmClear(cleared: string) {
  confirmation = {
    title: `Clear ${cleared}?`,
    description: `New SSH sessions in your workspaces won't have ${cleared}. Agents already running keep it until you restart them.`,
    action: "Clear",
    pendingLabel: "Clearing",
    run: async () => {
      names = await clearEnv(cleared);
      saved = "";
    },
  };
}
</script>

<section id="credentials" aria-labelledby="credentials-heading" class="scroll-mt-6">
  <h2 id="credentials-heading" class="text-lg font-semibold tracking-tight">Credentials</h2>
  <p class="mt-0.5 max-w-3xl text-sm text-foreground-muted">
    Each one becomes an environment variable in every new SSH session in your workspaces. Restart an
    agent that is already running to pick up a change. Values can't be read back, only replaced.
  </p>

  {#if names === null && !loadError}
    <Skeleton class="mt-4 h-40 w-full" />
    <span class="sr-only">Loading your credentials</span>
  {:else if loadError}
    <ErrorNotice class="mt-4" message={loadError} />
  {:else if names}
    <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
      {#if names.length > 0}
        <ul class="divide-y divide-border" aria-label="Credentials you have set">
          {#each names as set (set)}
            <li class="flex items-center gap-4 px-5 py-2.5">
              <span class="min-w-0 flex-1 truncate font-mono text-sm" title={set}>{set}</span>
              <span class="font-mono text-xs text-foreground-muted" aria-hidden="true">
                ••••••••
              </span>
              <Tooltip.Root>
                <Tooltip.Trigger>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Clear ${set}`}
                    class="text-foreground-muted hover:text-error"
                    onclick={() => confirmClear(set)}
                  >
                    <Trash aria-hidden="true" />
                  </Button>
                </Tooltip.Trigger>
                <Tooltip.Content>Clear</Tooltip.Content>
              </Tooltip.Root>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="px-5 pt-5 text-sm text-foreground-muted">
          No credentials yet. Without one, sign each agent in from inside the workspace.
        </p>
      {/if}

      <form
        onsubmit={submit}
        novalidate
        aria-label="Set a credential"
        class="flex flex-col gap-4 px-5 py-5 {names.length > 0 ? 'border-t border-border' : ''}"
      >
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="mr-1 text-xs text-foreground-muted">Common</span>
          {#each quickPicks as quick (quick.name)}
            <Button
              type="button"
              variant="outline"
              size="sm"
              aria-pressed={trimmedName === quick.name}
              class="h-6 px-2 font-mono text-[11px] {trimmedName === quick.name
                ? 'bg-secondary text-foreground'
                : 'text-foreground-muted'}"
              onclick={() => choose(quick.name)}
            >
              {quick.name}
            </Button>
          {/each}
        </div>

        <div class="grid gap-x-4 gap-y-5 sm:grid-cols-2">
          <TextField
            id="env-name"
            bind:value={name}
            maxlength={256}
            placeholder="GH_TOKEN"
            aria-invalid={nameProblem !== null}
          >
            {#snippet label()}Name{/snippet}
            {#snippet hint()}
              {#if nameProblem}
                <span class="text-error">{nameProblem}</span>
              {:else if pick}
                {#each segments(pick.hint) as segment, i (i)}{#if segment.code}<code
                      class="font-mono text-foreground"
                    >
                      {segment.text}
                    </code>{:else}{segment.text}{/if}{/each}
              {:else}
                Letters, digits and underscores, such as GH_TOKEN.
              {/if}
            {/snippet}
          </TextField>

          <TextField id="env-value" type="password" bind:value>
            {#snippet label()}Value{/snippet}
            {#snippet hint()}Sent once and stored as a Kubernetes Secret. It is never shown again.{/snippet}
          </TextField>
        </div>

        <div aria-live="polite" class="empty:hidden">
          {#if error}
            <ErrorNotice message={error} />
          {:else if saved}
            <p class="text-sm text-foreground-muted">
              Saved <span class="font-mono text-foreground">{saved}</span>. New SSH sessions get it;
              restart running agents.
            </p>
          {/if}
        </div>

        <div class="flex justify-end">
          <Button type="submit" disabled={!canSave} loading={pending} loadingLabel="Saving">
            {replacing ? `Replace ${trimmedName}` : "Save"}
          </Button>
        </div>
      </form>
    </Card.Root>
  {/if}
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
