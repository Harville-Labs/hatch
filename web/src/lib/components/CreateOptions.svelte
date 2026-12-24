<script lang="ts">
import { Checkbox } from "@sivir-ui/svelte/components/checkbox";
import * as Collapsible from "@sivir-ui/svelte/components/collapsible";
import type { Session } from "../api.ts";
import type { CreateFields } from "../create.ts";
import { imageSuggestion, needsTag } from "../format.ts";
import ArchSelect from "./ArchSelect.svelte";
import SizeSelect from "./SizeSelect.svelte";
import TextField from "./TextField.svelte";

let {
  options,
  architectures,
  fields = $bindable(),
}: { options: Session["options"]; architectures?: string[]; fields: CreateFields } = $props();

const suggestions = $derived(options.images.map(imageSuggestion));
const imageNeedsTag = $derived(
  fields.image.endsWith(":") || (fields.image !== "" && needsTag(fields.image)),
);
const summary = $derived(
  [
    fields.name.trim() || "named by hatch",
    fields.size,
    fields.disk,
    fields.docker && "Docker",
    fields.desktop && "Desktop",
    fields.arch,
  ]
    .filter(Boolean)
    .join(" · "),
);
</script>

<Collapsible.Root>
  <Collapsible.Trigger class="hover:no-underline">
    <span class="font-medium text-foreground">Options</span>
    <span class="min-w-0 truncate font-mono text-xs font-normal text-foreground-muted">
      {summary}
    </span>
  </Collapsible.Trigger>
  <Collapsible.Content class="[&>div]:p-0">
    <div class="grid gap-x-4 gap-y-5 pt-4 sm:grid-cols-2">
      <TextField id="ws-name" bind:value={fields.name} maxlength={63} placeholder="ws-k3v9q2">
        {#snippet label()}Name <span class="font-normal text-foreground-muted">
            (optional)
          </span>{/snippet}
        {#snippet hint()}Lowercase letters, digits and dashes. Also your SSH user. Empty picks one.{/snippet}
      </TextField>

      <SizeSelect id="ws-size" sizes={options.sizes} bind:value={fields.size} />

      <div class="sm:col-span-2">
        <TextField
          id="ws-image"
          bind:value={fields.image}
          list="ws-images"
          placeholder="hatch's workspace image"
        >
          {#snippet label()}Image <span class="font-normal text-foreground-muted">
              (optional)
            </span>{/snippet}
          {#snippet hint()}
            {#if imageNeedsTag}
              Type a tag or digest after the repository, such as <code
                class="font-mono text-foreground"
              >
                :v1.2.0
              </code>.
            {:else}
              Empty uses hatch's own image, which ships every Remote Control app and moves to each
              new release. An image you pick here stays pinned; it must be one your administrator
              allows.
            {/if}
          {/snippet}
        </TextField>
        <datalist id="ws-images">
          {#each suggestions as suggestion (suggestion)}
            <option value={suggestion}></option>
          {/each}
        </datalist>
      </div>

      <TextField id="ws-disk" bind:value={fields.disk}>
        {#snippet label()}Disk{/snippet}
        {#snippet hint()}Size of the home volume, such as 20Gi. Can't change later.{/snippet}
      </TextField>

      <TextField id="ws-ttl" bind:value={fields.ttl} placeholder="8h">
        {#snippet label()}Stop after <span class="font-normal text-foreground-muted">
            (optional)
          </span>{/snippet}
        {#snippet hint()}Leave empty to keep it until you delete it. Its home is kept.{/snippet}
      </TextField>

      <TextField id="ws-idle" bind:value={fields.idleTimeout} placeholder="30m">
        {#snippet label()}Sleep when unused for <span class="font-normal text-foreground-muted">
            (optional)
          </span>{/snippet}
        {#snippet hint()}Such as 30m, or never. Leave empty for hatch's default.{/snippet}
      </TextField>

      <Checkbox
        bind:checked={fields.docker}
        label="Docker"
        description="Runs a Docker daemon of its own beside the workspace."
      />
      <Checkbox
        bind:checked={fields.desktop}
        label="Desktop"
        description="Runs a display that GUI apps open on, for computer use."
      />

      <ArchSelect id="ws-arch" available={architectures} bind:value={fields.arch} />
    </div>
  </Collapsible.Content>
</Collapsible.Root>
