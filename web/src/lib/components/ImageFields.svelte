<script lang="ts">
import * as RadioGroup from "@sivir-ui/svelte/components/radio-group";
import TextField from "./TextField.svelte";

let {
  id,
  suggestions,
  followDefault = $bindable(true),
  image = $bindable(""),
  class: className = "",
}: {
  id: string;
  suggestions: string[];
  followDefault?: boolean;
  image?: string;
  class?: string;
} = $props();
</script>

<fieldset class="min-w-0 {className}">
  <legend
    class="[font-size:var(--font-size-label)] [font-weight:var(--font-weight-label)] leading-none"
  >
    Image
  </legend>
  <RadioGroup.Root
    name={id}
    bind:value={
      () => (followDefault ? "default" : "pinned"), (next) => (followDefault = next !== "pinned")
    }
    class="mt-3 gap-0 divide-y divide-border rounded-lg border border-border bg-card"
  >
    <div class="px-4 py-3">
      <RadioGroup.Item
        id={`${id}-default`}
        value="default"
        label="Default (latest release)"
        description="hatch's own image. It moves to each new release when hatch is upgraded: at its next start, or once nobody has used it for a while."
      />
    </div>
    <div class="flex flex-col gap-3 px-4 py-3">
      <RadioGroup.Item
        id={`${id}-pinned`}
        value="pinned"
        label="A specific image"
        description="Stays on this image until you change it."
      />
      {#if !followDefault}
        <div class="ml-6">
          <TextField id={`${id}-name`} bind:value={image} list={`${id}-images`}>
            {#snippet label()}Image name{/snippet}
            {#snippet hint()}One of the images your administrator allows.{/snippet}
          </TextField>
          <datalist id={`${id}-images`}>
            {#each suggestions as suggestion (suggestion)}
              <option value={suggestion}></option>
            {/each}
          </datalist>
        </div>
      {/if}
    </div>
  </RadioGroup.Root>
</fieldset>
