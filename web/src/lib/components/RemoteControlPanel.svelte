<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import type { SignIn, Workspace } from "../api.ts";
import { harnessLabel, remoteControlChoices } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import { describeWorking } from "../reconnect.ts";
import { WorkspaceSignIns } from "../signins.svelte.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import HarnessCard from "./HarnessCard.svelte";

let {
  workspace,
  logins,
  onChanged,
}: { workspace: Workspace; logins: Logins; onChanged: () => void } = $props();

let signIns = $state<WorkspaceSignIns | undefined>();
let confirmation = $state<Confirmation | null>(null);
let reconnectingAll = $state(false);

const harnesses = $derived(remoteControlChoices(workspace.remoteControl));
const running = $derived(workspace.state === "running");
const name = $derived(workspace.name);

$effect(() => {
  if (!running) {
    signIns = undefined;
    confirmation = null;
    return;
  }
  const next = new WorkspaceSignIns(name, () => onChanged());
  signIns = next;
  return next.start();
});

function confirmSignOut(signIn: SignIn) {
  const label = harnessLabel(signIn.harness);
  confirmation = {
    title: `Sign out of ${label}?`,
    description: `${workspace.name} loses its ${label} login, and its ${label} Remote Control stops until you sign in again.`,
    action: "Sign out",
    pendingLabel: "Signing out",
    run: async () => signIns?.signOut(signIn.harness),
  };
}

async function reconnect(chosen: string[]) {
  const current = signIns;
  if (current === undefined) return;
  const left = await Promise.all(chosen.map((harness) => current.reconnect(harness)));
  const working = chosen.filter((_, i) => left[i]);
  if (working.length === 0 || current !== signIns) return;
  confirmation = {
    ...describeWorking(name, working),
    action: "Stop and reconnect",
    pendingLabel: "Reconnecting",
    run: async () => {
      await Promise.all(working.map((harness) => current.reconnect(harness, true)));
    },
  };
}

async function reconnectAll() {
  reconnectingAll = true;
  await reconnect(harnesses);
  reconnectingAll = false;
}
</script>

<div class="mt-0.5 mb-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
  <p class="text-sm text-foreground-muted">
    Each app below drives this workspace once it is signed in and connected.
  </p>
  {#if signIns && harnesses.length > 1}
    <Button
      variant="outline"
      size="sm"
      class="self-start max-sm:h-11 sm:self-auto"
      loading={reconnectingAll}
      loadingLabel="Reconnecting"
      onclick={reconnectAll}
    >
      Reconnect all
    </Button>
  {/if}
</div>

<Card.Root class="gap-0 overflow-hidden p-0">
  <ul class="divide-y divide-border">
    {#each harnesses as harness (harness)}
      <HarnessCard
        name={workspace.name}
        workspaceState={workspace.state}
        {harness}
        reported={workspace.remoteControlStatus?.[harness]}
        signIn={signIns?.list?.find((s) => s.harness === harness)}
        {signIns}
        {logins}
        onSignOut={confirmSignOut}
        onReconnect={(harness) => reconnect([harness])}
      />
    {/each}
  </ul>
  {#if signIns?.error && signIns.list === null}
    <p class="border-t border-border px-5 py-3 text-xs text-foreground-muted" role="status">
      Couldn't read the sign-ins yet: {signIns.error} This page checks again in a few seconds.
    </p>
  {/if}
</Card.Root>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
