<script lang="ts">
import Pencil from "@lucide/svelte/icons/pencil";
import Trash from "@lucide/svelte/icons/trash-2";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { goto } from "$app/navigation";
import { createWorkspace, deleteTemplate, type Template } from "../api.ts";
import { describeTemplate } from "../create.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ErrorNotice from "./ErrorNotice.svelte";

let { templates = $bindable() }: { templates: Template[] } = $props();

let creating = $state("");
let error = $state("");
let confirmation = $state<Confirmation | null>(null);

async function create(template: Template) {
  creating = template.name;
  error = "";
  try {
    const created = await createWorkspace({ template: template.name });
    await goto(`/workspaces/${encodeURIComponent(created.name)}`);
  } catch (err) {
    error = `Couldn't create from ${template.name}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    creating = "";
  }
}

function askDelete(template: Template) {
  confirmation = {
    title: `Delete template ${template.name}?`,
    description: "Workspaces made from it keep running as they are.",
    action: "Delete template",
    pendingLabel: "Deleting",
    run: async () => {
      templates = await deleteTemplate(template.name);
    },
  };
}
</script>

<section id="templates" aria-labelledby="templates-heading" class="mt-10 scroll-mt-6">
  <h2 id="templates-heading" class="text-lg font-semibold tracking-tight">Templates</h2>
  <p class="mt-0.5 text-sm text-foreground-muted">
    Settings you saved from New workspace. Create makes one from a template in one step.
  </p>
  <div aria-live="polite" class="empty:hidden">
    {#if error}
      <ErrorNotice class="mt-4" message={error} />
    {/if}
  </div>
  <Card.Root class="mt-4 gap-0 overflow-hidden p-0">
    <ul class="divide-y divide-border">
      {#each templates as template (template.name)}
        <li class="flex flex-col gap-3 px-5 py-3.5 sm:flex-row sm:items-center sm:gap-4">
          <div class="min-w-0 flex-1">
            <h3 class="truncate font-mono text-base font-medium" title={template.name}>
              {template.name}
            </h3>
            <p
              class="mt-0.5 truncate font-mono text-xs text-foreground-muted"
              title={template.repo ?? ""}
            >
              {describeTemplate(template) || "hatch's defaults"}
            </p>
          </div>
          <div class="flex shrink-0 items-center gap-1">
            <Button
              size="sm"
              class="max-sm:h-11"
              loading={creating === template.name}
              loadingLabel="Creating"
              disabled={creating !== ""}
              onclick={() => create(template)}
            >
              Create
            </Button>
            <Button
              variant="outline"
              size="sm"
              class="max-sm:h-11"
              href={`/new?template=${encodeURIComponent(template.name)}`}
            >
              <Pencil aria-hidden="true" />Edit
            </Button>
            <Button
              variant="ghost"
              size="icon"
              aria-label={`Delete template ${template.name}`}
              class="text-foreground-muted hover:text-error max-sm:size-11"
              onclick={() => askDelete(template)}
            >
              <Trash aria-hidden="true" />
            </Button>
          </div>
        </li>
      {/each}
    </ul>
  </Card.Root>
  <ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
</section>
