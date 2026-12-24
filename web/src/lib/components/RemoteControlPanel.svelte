<script lang="ts">
import * as Card from "@sivir-ui/svelte/components/card";
import type { SignIn, Workspace } from "../api.ts";
import { harnessLabel, remoteControlChoices } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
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

const harnesses = $derived(remoteControlChoices(workspace.remoteControl));
const running = $derived(workspace.state === "running");
const name = $derived(workspace.name);

$effect(() => {
  if (!running) {
    signIns = undefined;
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
</script>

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
