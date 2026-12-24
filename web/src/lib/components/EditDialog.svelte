<script lang="ts">
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Modal from "@sivir-ui/svelte/components/modal";
import { type Session, updateWorkspace, type Workspace } from "../api.ts";
import { type Applied, applied, defaultImage, editForm, podEffect, updateBody } from "../edit.ts";
import { describeExpiry, imageSuggestion } from "../format.ts";
import { remoteControlChoices } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import ImageFields from "./ImageFields.svelte";
import RemoteControlFields from "./RemoteControlFields.svelte";
import SizeSelect from "./SizeSelect.svelte";
import TextField from "./TextField.svelte";

let {
  workspace,
  options,
  logins,
  now,
  onClose,
  onSaved,
}: {
  workspace: Workspace | null;
  options: Session["options"];
  logins: Logins;
  now: Date;
  onClose: () => void;
  onSaved: (applied: Applied | null, remoteControlAdded: boolean) => void;
} = $props();

let shown = $state<Workspace | null>(null);
let followDefault = $state(true);
let image = $state("");
let size = $state("");
let ttl = $state("");
let remoteControl = $state<string | null>(null);
let pending = $state(false);
let error = $state("");

const choices = $derived(remoteControlChoices(options.remoteControl));
const suggestions = $derived(options.images.map(imageSuggestion));
const body = $derived(
  shown ? updateBody(shown, { followDefault, image, size, ttl, remoteControl }, choices) : {},
);
const changed = $derived(Object.keys(body).length > 0);
const onPod = $derived(shown !== null && shown.state !== "suspended" ? podEffect(body) : "none");

$effect(() => {
  if (workspace === null) return;
  const form = editForm(workspace);
  shown = workspace;
  followDefault = form.followDefault;
  image = form.image;
  size = form.size;
  ttl = form.ttl;
  remoteControl = form.remoteControl;
  error = "";
});

function openChange(open: boolean) {
  if (!open) onClose();
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (shown === null || !changed) return;
  pending = true;
  error = "";
  try {
    const saved = await updateWorkspace(shown.name, body);
    const added = (saved.remoteControl ?? []).some(
      (harness) => !(shown?.remoteControl ?? []).includes(harness),
    );
    onSaved(applied(saved), added);
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  } finally {
    pending = false;
  }
}
</script>

<Modal.Root open={workspace !== null} onOpenChange={openChange} orientation="vertical">
  <Modal.Content size="xl" allowClickOutside={!pending} allowEscape={!pending}>
    <form onsubmit={submit} novalidate class="flex flex-col gap-5">
      <Modal.Header>
        <Modal.Title>Edit <span class="font-mono">{shown?.name}</span></Modal.Title>
        <Modal.Description>
          A new image{choices.length > 0 ? " or Remote Control setting" : ""} restarts the
          workspace's pod if it is running. A new size resizes it in place when it can. Its home
          directory stays.
        </Modal.Description>
      </Modal.Header>

      <div class="grid gap-x-4 gap-y-5 sm:grid-cols-2">
        <div class="sm:col-span-2">
          <SizeSelect id="edit-size" sizes={options.sizes} bind:value={size} />
        </div>

        <ImageFields
          id="edit-image"
          class="sm:col-span-2"
          {suggestions}
          bind:followDefault
          bind:image
        />

        <div class="sm:col-span-2">
          <TextField id="edit-ttl" bind:value={ttl} placeholder="8h">
            {#snippet label()}Stop after <span class="font-normal text-foreground-muted">
                (optional)
              </span>{/snippet}
            {#snippet hint()}
              From now. Empty keeps the current setting ({shown
                ? describeExpiry(shown.expiresAt, now).toLowerCase()
                : ""}); <code class="font-mono text-foreground">0</code> removes the expiry.
            {/snippet}
          </TextField>
        </div>

        {#if choices.length > 0 && shown}
          <RemoteControlFields
            id="edit-remote"
            class="sm:col-span-2"
            {choices}
            bind:value={remoteControl}
            current={shown.remoteControl}
            off
            {logins}
          />
        {/if}
      </div>

      <div aria-live="polite" class="flex flex-col gap-3 empty:hidden">
        {#if onPod === "restart"}
          <Alert.Root variant="warning">
            <Alert.Description class="text-sm text-foreground">
              Saving restarts <span class="font-mono">{shown?.name}</span> now{body.image ===
              defaultImage
                ? " on the default image"
                : body.image
                ? " on the new image"
                : ""}. Running processes, agents and SSH sessions in it stop; its home volume
              persists.
            </Alert.Description>
          </Alert.Root>
        {:else if onPod === "resize"}
          <Alert.Root variant="info">
            <Alert.Description class="text-sm text-foreground">
              Saving resizes <span class="font-mono">{shown?.name}</span> in place when it can, and
              its processes keep running. Less memory, or a runtime that can't resize it live,
              restarts it instead; its home volume persists.
            </Alert.Description>
          </Alert.Root>
        {/if}
        {#if error}
          <ErrorNotice message={error} />
        {/if}
      </div>

      <div class="flex justify-end gap-2">
        <Button type="button" variant="ghost" onclick={onClose}>Cancel</Button>
        <Button
          type="submit"
          disabled={!changed}
          loading={pending}
          loadingLabel={onPod === "none" ? "Saving" : "Applying the change"}
        >
          Save changes
        </Button>
      </div>
    </form>
  </Modal.Content>
</Modal.Root>
