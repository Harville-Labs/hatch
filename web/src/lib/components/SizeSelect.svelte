<script lang="ts">
import { Label } from "@sivir-ui/svelte/components/label";
import * as Select from "@sivir-ui/svelte/components/select";
import type { Size } from "../api.ts";
import { describeSize } from "../format.ts";

let { id, sizes, value = $bindable("") }: { id: string; sizes: Size[]; value?: string } = $props();

const selected = $derived(sizes.find((option) => option.name === value));
</script>

<div class="flex min-w-0 flex-col gap-1.5">
  <Label id={`${id}-label`}>Size</Label>
  <Select.Root bind:value>
    <!-- Sivir types Trigger props without ARIA or id; the button still receives them. -->
    <Select.Trigger
      {...{ id, "aria-labelledby": `${id}-label ${id}` }}
      class="w-full font-mono text-sm"
    >
      {selected ? describeSize(selected) : value || "custom"}
    </Select.Trigger>
    <Select.Content>
      {#each sizes as option (option.name)}
        <Select.Item value={option.name} label={describeSize(option)} class="font-mono text-sm">
          {describeSize(option)}
        </Select.Item>
      {/each}
    </Select.Content>
  </Select.Root>
</div>
