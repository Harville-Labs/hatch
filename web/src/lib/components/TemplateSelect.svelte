<script lang="ts">
import { Label } from "@sivir-ui/svelte/components/label";
import * as Select from "@sivir-ui/svelte/components/select";
import type { Template } from "../api.ts";
import { describeTemplate } from "../create.ts";

let {
  templates,
  value = $bindable(""),
  onPick,
}: {
  templates: Template[];
  value?: string;
  onPick: (template: Template | undefined) => void;
} = $props();

const blank = "(blank)";

function pick(next: string) {
  value = next === blank ? "" : next;
  onPick(templates.find((t) => t.name === value));
}
</script>

<div class="flex min-w-0 flex-col gap-1.5">
  <Label id="ws-template-label">Start from</Label>
  <Select.Root bind:value={() => value || blank, pick}>
    <Select.Trigger
      {...{ id: "ws-template", "aria-labelledby": "ws-template-label ws-template" }}
      class="w-full font-mono text-sm"
    >
      {value || "Blank"}
    </Select.Trigger>
    <Select.Content>
      <Select.Item value={blank} label="Blank" class="text-sm">Blank</Select.Item>
      {#each templates as template (template.name)}
        <Select.Item value={template.name} label={template.name} class="text-sm">
          <span class="font-mono">{template.name}</span>
          <span class="ml-2 truncate text-xs text-foreground-muted">
            {describeTemplate(template)}
          </span>
        </Select.Item>
      {/each}
    </Select.Content>
  </Select.Root>
</div>
