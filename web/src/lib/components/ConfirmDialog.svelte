<script lang="ts" module>
export type Confirmation = {
  title: string;
  description: string;
  action: string;
  pendingLabel: string;
  run: () => Promise<void>;
};
</script>

<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Modal from "@sivir-ui/svelte/components/modal";
import ErrorNotice from "./ErrorNotice.svelte";

let { confirmation, onClose }: { confirmation: Confirmation | null; onClose: () => void } =
  $props();

let pending = $state(false);
let error = $state("");
let shown = $state<Confirmation | null>(null);

$effect(() => {
  if (confirmation === null) return;
  shown = confirmation;
  error = "";
});

function openChange(open: boolean) {
  if (!open) onClose();
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (confirmation === null) return;
  pending = true;
  error = "";
  try {
    await confirmation.run();
    onClose();
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<Modal.Root open={confirmation !== null} onOpenChange={openChange} orientation="vertical">
  <Modal.Content role="alertdialog" size="md" allowClickOutside={!pending} allowEscape={!pending}>
    <form onsubmit={submit} class="flex flex-col gap-4">
      <Modal.Header>
        <Modal.Title>{shown?.title}</Modal.Title>
        <Modal.Description class="wrap-anywhere">{shown?.description}</Modal.Description>
      </Modal.Header>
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
          loading={pending}
          loadingLabel={shown?.pendingLabel}
        >
          {shown?.action}
        </Button>
      </div>
    </form>
  </Modal.Content>
</Modal.Root>
