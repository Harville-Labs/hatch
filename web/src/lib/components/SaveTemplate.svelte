<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { saveTemplate, type Template, type WorkspaceSettings } from "../api.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import TextField from "./TextField.svelte";

let {
  settings,
  name = $bindable(""),
  onSaved,
}: {
  settings: () => WorkspaceSettings;
  name?: string;
  onSaved: (templates: Template[]) => void;
} = $props();

let pending = $state(false);
let error = $state("");
let saved = $state("");

async function save() {
  pending = true;
  error = "";
  saved = "";
  try {
    const templates = await saveTemplate(name.trim(), settings());
    saved = name.trim();
    onSaved(templates);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<div class="flex flex-col gap-3">
  <div class="flex flex-col gap-3 sm:flex-row sm:items-end">
    <div class="min-w-0 flex-1">
      <TextField id="template-name" bind:value={name} maxlength={63} placeholder="my-app">
        {#snippet label()}Save these settings as a template{/snippet}
        {#snippet hint()}Lowercase letters, digits and dashes. Saving a name you have replaces it.{/snippet}
      </TextField>
    </div>
    <Button
      type="button"
      variant="outline"
      class="sm:mb-5 max-sm:h-11"
      disabled={name.trim() === ""}
      loading={pending}
      loadingLabel="Saving"
      onclick={save}
    >
      Save template
    </Button>
  </div>
  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice message={error} />
    {:else if saved}
      <p class="text-xs text-success" role="status">
        Saved {saved}. It's on your
        <a href="/#templates" class="underline underline-offset-2">Workspaces</a> page.
      </p>
    {/if}
  </div>
</div>
