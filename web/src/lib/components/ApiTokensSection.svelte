<script lang="ts">
import KeyRound from "@lucide/svelte/icons/key-round";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { type ApiToken, type CreatedToken, listTokens, revokeToken } from "../api.ts";
import { describeScope, describeToken, installCommand } from "../tokens.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import CopyLine from "./CopyLine.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import NewTokenForm from "./NewTokenForm.svelte";

let { now }: { now: Date } = $props();

let tokens = $state<ApiToken[] | null>(null);
let loadError = $state("");
let fresh = $state<CreatedToken | null>(null);
let confirmation = $state<Confirmation | null>(null);
let origin = $state("");

onMount(async () => {
  origin = window.location.origin;
  try {
    tokens = await listTokens();
  } catch (err) {
    loadError = `Couldn't load your API tokens: ${err instanceof Error ? err.message : String(err)}`;
  }
});

function created(next: CreatedToken) {
  fresh = next;
  const { token: _secret, ...listed } = next;
  tokens = [...(tokens ?? []).filter((t) => t.name !== next.name), listed];
}

function confirmRevoke(token: ApiToken) {
  confirmation = {
    title: token.scopes ? `Disconnect ${token.name}?` : `Revoke ${token.name}?`,
    description: token.scopes
      ? `${token.name} can no longer reach hatch, and the SSH keys it added are removed. Workspaces it made stay.`
      : `Anything that uses ${token.name} can no longer reach hatch.`,
    action: token.scopes ? "Disconnect" : "Revoke",
    pendingLabel: token.scopes ? "Disconnecting" : "Revoking",
    run: async () => {
      tokens = await revokeToken(token.name);
      if (fresh?.name === token.name) fresh = null;
    },
  };
}
</script>

<section id="tokens" aria-labelledby="tokens-heading" class="scroll-mt-6">
  <h2 id="tokens-heading" class="text-lg font-semibold tracking-tight">Apps and API tokens</h2>
  <p class="mt-0.5 max-w-3xl text-sm text-foreground-muted">
    A token lets a bot or script use hatch's MCP tools as you, such as an orchestrator that hands
    coding tasks to agents in your workspaces. An app you connect gets a token of its own, limited
    to what you allowed. No token can make or revoke tokens.
  </p>

  {#if loadError}
    <ErrorNotice class="mt-4" message={loadError} />
  {:else if tokens === null}
    <Skeleton class="mt-4 h-40 w-full" />
    <span class="sr-only">Loading your API tokens</span>
  {:else}
    <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
      <div aria-live="polite" class="empty:hidden">
        {#if fresh}
          <Alert.Root variant="success" class="m-4 mb-0 flex flex-col gap-3">
            <Alert.Description class="text-sm text-foreground">
              <span class="font-medium">{fresh.name}</span> is ready. Copy it now: you won't see it
              again.
            </Alert.Description>
            <CopyLine kind="url" text={fresh.token} label={`Copy the ${fresh.name} token`} />
            <div class="flex justify-end">
              <Button variant="ghost" size="sm" onclick={() => (fresh = null)}>
                I've copied it
              </Button>
            </div>
          </Alert.Root>
        {/if}
      </div>

      {#if tokens.length > 0}
        <ul
          class="divide-y divide-border {fresh ? 'mt-4 border-t border-border' : ''}"
          aria-label="Your API tokens"
        >
          {#each tokens as token (token.name)}
            {@const line = describeToken(token, now)}
            <li class="flex items-start gap-3 px-5 py-3.5">
              <KeyRound class="mt-0.5 size-4 shrink-0 text-foreground-muted" aria-hidden="true" />
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 items-center gap-2">
                  <span class="truncate text-sm font-medium" title={token.name}>{token.name}</span>
                  {#if token.expired}
                    <Badge variant="error" class="h-5 px-1.5 py-0 font-mono text-[11px]">
                      expired
                    </Badge>
                  {/if}
                </div>
                <p class="mt-0.5 text-xs text-foreground-muted">{line}</p>
                {#if token.scopes}
                  <ul class="mt-1 list-disc pl-4 text-xs text-foreground-muted">
                    {#each token.scopes as scope (scope)}
                      <li>{describeScope(scope)}</li>
                    {/each}
                  </ul>
                {/if}
              </div>
              <Button
                variant="ghost"
                size="sm"
                class="text-foreground-muted hover:text-error"
                aria-label={`${token.scopes ? "Disconnect" : "Revoke"} ${token.name}`}
                onclick={() => confirmRevoke(token)}
              >
                {token.scopes ? "Disconnect" : "Revoke"}
              </Button>
            </li>
          {/each}
        </ul>
      {:else if !fresh}
        <p class="px-5 pt-5 text-sm text-foreground-muted">No tokens yet.</p>
      {/if}

      <NewTokenForm
        class="px-5 py-5 {tokens.length > 0 || fresh ? 'border-t border-border' : ''}"
        onCreated={created}
      />

      <div class="flex flex-col gap-2 border-t border-border bg-background px-5 py-4">
        <p class="text-sm text-foreground-muted">
          Install crew on the bot's machine with this command, then store the token with
          <code class="font-mono text-foreground">crew hatch login</code>.
        </p>
        <CopyLine kind="url" text={installCommand(origin)} label="Copy the install command" />
      </div>
    </Card.Root>
  {/if}
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
