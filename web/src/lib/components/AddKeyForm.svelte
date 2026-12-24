<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { Label } from "@sivir-ui/svelte/components/label";
import { Textarea } from "@sivir-ui/svelte/components/textarea";
import { summarizeKeyLine } from "../account.ts";
import { addKey, type SshKey } from "../api.ts";
import ErrorNotice from "./ErrorNotice.svelte";

let {
  onAdded,
  onCancel,
  class: className = "",
}: { onAdded: (keys: SshKey[]) => void; onCancel?: () => void; class?: string } = $props();

let line = $state("");
let pending = $state(false);
let error = $state("");

const summary = $derived(summarizeKeyLine(line));
const sendable = $derived(summary.kind === "key" || summary.kind === "problem");

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!sendable) return;
  pending = true;
  error = "";
  try {
    const keys = await addKey(line.trim());
    line = "";
    onAdded(keys);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<form onsubmit={submit} novalidate class="flex flex-col gap-4 {className}">
  <div class="flex min-w-0 flex-col gap-1.5">
    <Label for="key-line">Public key</Label>
    <Textarea
      id="key-line"
      bind:value={line}
      oninput={() => (error = "")}
      rows={3}
      autocomplete="off"
      spellcheck="false"
      placeholder="ssh-ed25519 AAAA… you@laptop"
      aria-describedby="key-line-hint"
      aria-invalid={summary.kind === "problem" || summary.kind === "private"}
      class="border-border-strong font-mono text-sm break-all"
    />
    <p id="key-line-hint" class="text-xs text-foreground-muted">
      {#if summary.kind === "problem" || summary.kind === "private"}
        <span class="text-error">{summary.message}</span>
      {:else if summary.kind === "key"}
        <span class="font-mono text-foreground">{summary.type}</span>{summary.comment
          ? ` · ${summary.comment}`
          : " · no comment"}
      {:else}
        Paste the contents of <code class="font-mono text-foreground">~/.ssh/id_ed25519.pub</code>.
        No key yet? Create one with
        <code class="font-mono text-foreground">ssh-keygen -t ed25519</code>.
      {/if}
    </p>
  </div>
  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice message={error} />
    {/if}
  </div>
  <div class="flex justify-end gap-2">
    {#if onCancel}
      <Button type="button" variant="ghost" onclick={onCancel}>Cancel</Button>
    {/if}
    <Button type="submit" disabled={!sendable} loading={pending} loadingLabel="Adding">
      Add key
    </Button>
  </div>
</form>
