<script lang="ts">
import { Input, type InputProps } from "@sivir-ui/svelte/components/input";
import { Label } from "@sivir-ui/svelte/components/label";
import type { Snippet } from "svelte";

let {
  id,
  label,
  hint,
  value = $bindable(""),
  ...rest
}: {
  id: string;
  label: Snippet;
  hint?: Snippet;
  value?: string;
} & Omit<InputProps, "id" | "value" | "label"> = $props();
</script>

<div class="flex min-w-0 flex-col gap-1.5">
  <Label for={id}>{@render label()}</Label>
  <Input
    {id}
    bind:value
    autocomplete="off"
    spellcheck="false"
    aria-describedby={hint ? `${id}-hint` : undefined}
    class="border-border-strong font-mono text-sm"
    {...rest}
  />
  {#if hint}
    <p id={`${id}-hint`} class="text-xs text-foreground-muted">{@render hint()}</p>
  {/if}
</div>
