<script lang="ts">
import KeyRound from "@lucide/svelte/icons/key-round";
import Laptop from "@lucide/svelte/icons/laptop";
import Plus from "@lucide/svelte/icons/plus";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { listKeys, removeKey, type SshKey } from "../api.ts";
import { keyGroups } from "../computers.ts";
import AddKeyForm from "./AddKeyForm.svelte";
import AskAgent from "./AskAgent.svelte";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";

let { now }: { now: Date } = $props();

let keys = $state<SshKey[] | null>(null);
let loadError = $state("");
let adding = $state(false);
let confirmation = $state<Confirmation | null>(null);

const groups = $derived(keys === null ? null : keyGroups(keys, now));

onMount(async () => {
  try {
    keys = await listKeys();
  } catch (err) {
    loadError = `Couldn't load your computers and keys: ${err instanceof Error ? err.message : String(err)}`;
  }
});

function confirmRevoke(key: SshKey, title: string, description: string) {
  confirmation = {
    title,
    description,
    action: "Revoke",
    pendingLabel: "Revoking",
    run: async () => {
      keys = await removeKey(key.fingerprint);
    },
  };
}
</script>

<section id="computers" aria-labelledby="computers-heading" class="scroll-mt-6">
  <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
    <div>
      <h2 id="computers-heading" class="text-lg font-semibold tracking-tight">
        Computers and SSH keys
      </h2>
      <p class="mt-0.5 max-w-2xl text-sm text-foreground-muted">
        Each can SSH into all your workspaces. Your private keys stay on your computers.
      </p>
    </div>
    {#if keys && keys.length > 0 && !adding}
      <Button variant="outline" class="self-start sm:self-auto" onclick={() => (adding = true)}>
        <Plus aria-hidden="true" />Add a key by hand
      </Button>
    {/if}
  </div>

  {#if loadError}
    <ErrorNotice class="mt-4" message={loadError} />
  {:else if groups === null}
    <Skeleton class="mt-4 h-24 w-full" />
    <span class="sr-only">Loading your computers and keys</span>
  {:else}
    <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
      {#if groups.computers.length === 0 && groups.keys.length === 0}
        <div class="grid gap-6 px-5 py-5 md:grid-cols-2">
          <AskAgent />
          <div>
            <p class="text-sm text-foreground-muted">Or paste a public key yourself:</p>
            <AddKeyForm class="mt-2" onAdded={(next) => (keys = next)} />
          </div>
        </div>
      {:else}
        <ul class="divide-y divide-border">
          {#each groups.computers as computer (computer.key.fingerprint)}
            <li class="flex items-start gap-3 px-5 py-3.5">
              <Laptop class="mt-0.5 size-4 shrink-0 text-foreground-muted" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 items-center gap-2">
                  <span class="truncate text-sm font-medium" title={computer.name}>
                    {computer.name}
                  </span>
                  {#if computer.expired}
                    <Badge variant="error" class="h-5 px-1.5 py-0 font-mono text-[11px]">
                      expired
                    </Badge>
                  {/if}
                </div>
                <p class="mt-0.5 text-xs text-foreground-muted">
                  {[
                    computer.origin && `via ${computer.origin}`,
                    computer.connected,
                    computer.lastUsed,
                    computer.expiry,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
                {#if computer.expired}
                  <p class="mt-1 text-xs text-foreground-muted">
                    Ask the agent on it to connect again, or revoke it.
                  </p>
                {/if}
              </div>
              <Button
                variant="ghost"
                size="sm"
                class="text-foreground-muted hover:text-error"
                aria-label={`Revoke ${computer.name}`}
                onclick={() =>
                  confirmRevoke(
                    computer.key,
                    `Revoke ${computer.name}?`,
                    `Its key stops working for all your workspaces, and its open SSH sessions end within a minute. Its agent can connect it again later.`,
                  )}
              >
                Revoke
              </Button>
            </li>
          {/each}
          {#each groups.keys as key (key.fingerprint)}
            <li class="flex items-start gap-3 px-5 py-3.5">
              <KeyRound class="mt-0.5 size-4 shrink-0 text-foreground-muted" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 items-baseline gap-2">
                  <span class="truncate text-sm font-medium" title={key.comment}>
                    {key.comment || "No comment"}
                  </span>
                  <span class="shrink-0 font-mono text-xs text-foreground-muted">{key.type}</span>
                </div>
                <p
                  class="mt-0.5 truncate font-mono text-xs text-foreground-muted"
                  title={key.fingerprint}
                >
                  Added by hand · {key.fingerprint}
                </p>
              </div>
              <Button
                variant="ghost"
                size="sm"
                class="text-foreground-muted hover:text-error"
                aria-label={`Revoke ${key.comment || key.fingerprint}`}
                onclick={() =>
                  confirmRevoke(
                    key,
                    `Revoke ${key.comment || key.type}?`,
                    `${key.fingerprint} can no longer sign in to your workspaces, and its open SSH sessions end within a minute.`,
                  )}
              >
                Revoke
              </Button>
            </li>
          {/each}
        </ul>
        {#if !adding}
          <AskAgent class="border-t border-border bg-background px-5 py-4" />
        {/if}
        {#if adding}
          <AddKeyForm
            class="border-t border-border px-5 py-5"
            onAdded={(next) => {
              keys = next;
              adding = false;
            }}
            onCancel={() => (adding = false)}
          />
        {/if}
      {/if}
    </Card.Root>
  {/if}
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
