<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Modal from "@sivir-ui/svelte/components/modal";
import { deleteWorkspace } from "../api.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import TextField from "./TextField.svelte";

let {
  name,
  onClose,
  onDeleted,
  remove = deleteWorkspace,
}: {
  name: string | null;
  onClose: () => void;
  onDeleted: (name: string) => void;
  remove?: (name: string) => Promise<void>;
} = $props();

let typed = $state("");
let pending = $state(false);
let error = $state("");
let shown = $state("");

$effect(() => {
  if (name === null) return;
  shown = name;
  typed = "";
  error = "";
});

function openChange(open: boolean) {
  if (!open) onClose();
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (name === null || typed !== name) return;
  pending = true;
  error = "";
  try {
    await remove(name);
    onDeleted(name);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<Modal.Root open={name !== null} onOpenChange={openChange} orientation="vertical">
  <Modal.Content role="alertdialog" size="lg" allowClickOutside={!pending} allowEscape={!pending}>
    <form onsubmit={submit} class="flex flex-col gap-4">
      <Modal.Header>
        <Modal.Title>Delete {shown}?</Modal.Title>
        <Modal.Description>
          This deletes the workspace and its home volume. Files in it can't be recovered.
        </Modal.Description>
      </Modal.Header>
      <TextField id="delete-confirm" bind:value={typed}>
        {#snippet label()}Type <span class="font-mono">{shown}</span> to confirm{/snippet}
      </TextField>
      <div aria-live="polite" class="empty:hidden">
        {#if error}
          <ErrorNotice message={error} />
        {/if}
      </div>
      <div class="flex justify-end gap-2">
        <Button type="button" variant="ghost" onclick={onClose}>Cancel</Button>
        <Button
          type="submit"
          variant="destructive"
          disabled={typed !== name}
          loading={pending}
          loadingLabel="Deleting"
        >
          Delete workspace
        </Button>
      </div>
    </form>
  </Modal.Content>
</Modal.Root>
