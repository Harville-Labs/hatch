<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";
import { type ForgeName, forgeStatus, forgeStep, forges, scopeMeaning } from "../forges.ts";
import { describeUpdated } from "../format.ts";
import type { LoginController, LoginFlow } from "../login.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import ProviderCard from "./ProviderCard.svelte";
import TextField from "./TextField.svelte";

let {
  name,
  flow,
  controller,
  now,
  onSignOut,
}: {
  name: ForgeName;
  flow: LoginFlow;
  controller: LoginController;
  now: Date;
  onSignOut: () => void;
} = $props();

const forge = $derived(forges[name]);
const step = $derived(forgeStep(flow.login));
const status = $derived(forgeStatus(flow.login));
const scopes = $derived(flow.login.scopes ?? []);

let host = $state("");
let token = $state("");

function link() {
  const chosen = host.trim();
  controller.start(chosen === "" ? flow.login.host : chosen);
}

function sendToken() {
  const sent = token.trim();
  token = "";
  if (sent !== "") controller.sendCode(sent);
}
</script>

<ProviderCard title={forge.label} status={status.label} tone={status.tone} pulse={flow.polling}>
  {#if step.step === "linked"}
    <p>
      Agents in every workspace use <code class="font-mono text-foreground">{forge.cli}</code> and
      git over HTTPS as
      <span class="font-mono text-foreground">@{step.account}</span> on
      <span class="font-mono text-foreground">{step.host}</span>.
    </p>
  {:else}
    <p>
      Link it once and agents in every workspace use <code class="font-mono text-foreground">
        {forge.cli}
      </code> and git over HTTPS as you. They can read the token, so link an account you'd let them
      act as.
    </p>
  {/if}

  {#if scopes.length > 0}
    <details class="group text-xs">
      <summary class="cursor-pointer select-none text-foreground-muted hover:text-foreground">
        What the token can do: <span class="font-mono">{scopes.join(", ")}</span>
      </summary>
      <ul class="mt-1.5 flex flex-col gap-1 pl-3">
        {#each scopes as scope (scope)}
          <li><span class="font-mono text-foreground">{scope}</span>: {scopeMeaning(scope)}</li>
        {/each}
      </ul>
    </details>
  {/if}

  {#if step.step === "linked"}
    <div class="flex flex-wrap items-center justify-between gap-3">
      <span class="text-xs">{describeUpdated(flow.login.updatedAt, now)}</span>
      <div class="flex gap-2">
        <Button
          variant="outline"
          size="sm"
          loading={flow.busy === "start"}
          loadingLabel="Starting"
          onclick={() => controller.start(step.host)}
        >
          Re-link
        </Button>
        <Button variant="outline" size="sm" onclick={onSignOut}>Sign out</Button>
      </div>
    </div>
  {:else if step.step === "unlinked"}
    <form
      class="m-0 flex min-w-0 flex-col gap-2 sm:flex-row sm:items-end"
      onsubmit={(event) => {
        event.preventDefault();
        link();
      }}
    >
      <div class="min-w-0 flex-1">
        <TextField id={`forge-${name}-host`} bind:value={host} placeholder={flow.login.host}>
          {#snippet label()}Host{/snippet}
          {#snippet hint()}{forge.hostHint}{/snippet}
        </TextField>
      </div>
      <Button
        type="submit"
        class="self-start sm:mb-5.5 sm:self-auto"
        loading={flow.busy === "start"}
        loadingLabel="Starting"
      >
        {step.failed ? `Link ${forge.label} again` : `Link ${forge.label}`}
      </Button>
    </form>
    {#if step.failed}
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span>
          An earlier link to <span class="font-mono">{flow.login.host}</span> may still work. Sign
          out to remove it, or to link another host.
        </span>
        <Button variant="outline" size="sm" onclick={onSignOut}>Sign out</Button>
      </div>
    {/if}
  {:else if step.step === "starting"}
    <p class="text-xs">
      Starting {forge.cli} for <span class="font-mono">{flow.login.host}</span>. This takes a few
      seconds.
    </p>
  {:else if step.step === "device"}
    <ol class="flex list-decimal flex-col gap-3 pl-4 marker:text-foreground-muted">
      <li>
        <span>Copy this one-time code.</span>
        <div class="mt-1.5 flex items-center gap-2">
          <code
            class="rounded-sm bg-secondary px-2 py-1 font-mono text-base tracking-widest text-foreground"
          >
            {step.code}
          </code>
          <CopyButton text={step.code} label="Copy the code" />
        </div>
      </li>
      <li>
        <span>
          Enter it on {forge.label} and authorize GitHub CLI. This page updates by itself.
        </span>
        <div class="mt-1.5">
          <Button
            href={step.url}
            target="_blank"
            rel="noopener noreferrer"
            variant="outline"
            size="sm"
            class="gap-1"
          >
            Open {forge.label}<ArrowUpRight class="size-3.5" aria-hidden="true" />
          </Button>
        </div>
      </li>
    </ol>
  {:else if step.step === "token"}
    <ol class="flex list-decimal flex-col gap-3 pl-4 marker:text-foreground-muted">
      <li>
        <span>
          Make a personal access token. The page fills in its name and scopes; pick an expiry.
        </span>
        <div class="mt-1.5">
          <Button
            href={step.url}
            target="_blank"
            rel="noopener noreferrer"
            variant="outline"
            size="sm"
            class="gap-1"
          >
            Make a token<ArrowUpRight class="size-3.5" aria-hidden="true" />
          </Button>
        </div>
      </li>
      <li>
        <span>
          Paste it here. hatch checks its scopes, then keeps it only on your login volume.
        </span>
        <form
          class="m-0 mt-1.5 flex min-w-0 flex-col gap-2 sm:flex-row sm:items-end"
          onsubmit={(event) => {
            event.preventDefault();
            sendToken();
          }}
        >
          <div class="min-w-0 flex-1">
            <TextField
              id={`forge-${name}-token`}
              type="password"
              bind:value={token}
              placeholder="glpat-…"
            >
              {#snippet label()}Token{/snippet}
            </TextField>
          </div>
          <Button
            type="submit"
            class="self-start sm:self-auto"
            disabled={token.trim() === ""}
            loading={flow.busy === "code"}
            loadingLabel="Checking"
          >
            Link
          </Button>
        </form>
      </li>
    </ol>
  {/if}

  <div aria-live="polite" class="empty:hidden">
    {#if flow.error}
      <ErrorNotice message={flow.error} />
    {/if}
  </div>
</ProviderCard>
