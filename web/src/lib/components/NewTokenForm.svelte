<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { Label } from "@sivir-ui/svelte/components/label";
import * as Select from "@sivir-ui/svelte/components/select";
import { type CreatedToken, createToken } from "../api.ts";
import { defaultLifetime, lifetimes, tokenNameProblem } from "../tokens.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import TextField from "./TextField.svelte";

let {
  onCreated,
  class: className = "",
}: { onCreated: (created: CreatedToken) => void; class?: string } = $props();

let name = $state("");
let expiresIn = $state(defaultLifetime);
let pending = $state(false);
let error = $state("");

const trimmed = $derived(name.trim());
const problem = $derived(tokenNameProblem(trimmed));
const lifetime = $derived(lifetimes.find((l) => l.expiresIn === expiresIn));

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (trimmed === "" || problem !== null) return;
  pending = true;
  error = "";
  try {
    const created = await createToken(trimmed, expiresIn);
    name = "";
    expiresIn = defaultLifetime;
    onCreated(created);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<form
  onsubmit={submit}
  novalidate
  aria-label="Make an API token"
  class="flex flex-col gap-4 {className}"
>
  <div class="grid gap-x-4 gap-y-5 sm:grid-cols-[1fr_12rem]">
    <TextField
      id="token-name"
      bind:value={name}
      oninput={() => (error = "")}
      maxlength={63}
      placeholder="grok"
      aria-invalid={problem !== null}
    >
      {#snippet label()}Name{/snippet}
      {#snippet hint()}
        {#if problem}
          <span class="text-error">{problem}</span>
        {:else}
          Who or what will use it, such as the bot's name.
        {/if}
      {/snippet}
    </TextField>
    <div class="flex min-w-0 flex-col gap-1.5">
      <Label id="token-expiry-label">Expires after</Label>
      <Select.Root bind:value={expiresIn}>
        <!-- Sivir types Trigger props without ARIA or id; the button still receives them. -->
        <Select.Trigger
          {...{ id: "token-expiry", "aria-labelledby": "token-expiry-label token-expiry" }}
          class="w-full text-sm"
        >
          {lifetime?.label ?? expiresIn}
        </Select.Trigger>
        <Select.Content>
          {#each lifetimes as option (option.expiresIn)}
            <Select.Item value={option.expiresIn} label={option.label} class="text-sm">
              {option.label}
            </Select.Item>
          {/each}
        </Select.Content>
      </Select.Root>
    </div>
  </div>

  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice message={error} />
    {/if}
  </div>

  <div class="flex justify-end">
    <Button
      type="submit"
      disabled={trimmed === "" || problem !== null}
      loading={pending}
      loadingLabel="Making"
    >
      Make token
    </Button>
  </div>
</form>
