<script lang="ts">
import { Label } from "@sivir-ui/svelte/components/label";
import * as Select from "@sivir-ui/svelte/components/select";
import { archChoices, describeArch } from "../arch.ts";

let {
  id,
  available,
  value = $bindable(""),
}: { id: string; available: string[] | undefined; value?: string } = $props();

const choices = $derived(archChoices(available));
</script>

{#if choices.length > 0}
  <div class="flex min-w-0 flex-col gap-1.5">
    <Label id={`${id}-label`}>CPU architecture</Label>
    <Select.Root bind:value>
      <!-- Sivir types Trigger props without ARIA or id; the button still receives them. -->
      <Select.Trigger
        {...{ id, "aria-labelledby": `${id}-label ${id}`, "aria-describedby": `${id}-hint` }}
        class="w-full font-mono text-sm"
      >
        {describeArch(value)}
      </Select.Trigger>
      <Select.Content>
        {#each choices as choice (choice)}
          <Select.Item value={choice} label={describeArch(choice)} class="font-mono text-sm">
            {describeArch(choice)}
          </Select.Item>
        {/each}
      </Select.Content>
    </Select.Root>
    <p id={`${id}-hint`} class="text-xs text-foreground-muted">
      Pins it to nodes of one architecture. Can't change later.
    </p>
  </div>
{/if}
