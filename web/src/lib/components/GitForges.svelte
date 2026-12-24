<script lang="ts">
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { type ForgeName, forgeNames, forges } from "../forges.ts";
import type { Logins } from "../logins.svelte.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ForgeCard from "./ForgeCard.svelte";
import ProviderCard from "./ProviderCard.svelte";

let { logins, now }: { logins: Logins; now: Date } = $props();

let confirmation = $state<Confirmation | null>(null);

function confirmSignOut(name: ForgeName) {
  const controller = logins.controller(name);
  const login = logins.flow(name)?.login;
  if (!controller || !login) return;
  const { label } = forges[name];
  confirmation = {
    title: `Sign out of ${label}?`,
    description:
      name === "github"
        ? `Every workspace loses ${label}, and hatch asks ${login.host} to revoke the token. You can link it again here.`
        : `Every workspace loses ${label}, and hatch revokes the token on ${login.host}. You can link it again here.`,
    action: "Sign out",
    pendingLabel: "Signing out",
    run: async () => {
      await controller.end();
      const error = logins.flow(name)?.error;
      if (error) throw new Error(error);
    },
  };
}
</script>

<section id="forges" aria-labelledby="forges-heading" class="scroll-mt-6">
  <h2 id="forges-heading" class="text-lg font-semibold tracking-tight">GitHub and GitLab</h2>
  <p class="mt-0.5 max-w-2xl text-sm text-foreground-muted">
    Let your agents clone, push and open pull requests as you. The token stays on your login volume;
    hatch never shows it back.
  </p>

  <div class="mt-4 grid gap-4 md:grid-cols-2">
    {#each forgeNames as name (name)}
      {@const flow = logins.flow(name)}
      {@const controller = logins.controller(name)}
      {#if !logins.settled}
        <Skeleton class="h-40 w-full" />
      {:else if flow && controller}
        <ForgeCard {name} {flow} {controller} {now} onSignOut={() => confirmSignOut(name)} />
      {:else}
        <ProviderCard title={forges[name].label} status="per workspace" tone="neutral">
          <p>
            This hatch doesn't share logins, so sign in over SSH in each workspace with
            <code class="font-mono text-foreground">{forges[name].cli} auth login</code>.
          </p>
        </ProviderCard>
      {/if}
    {/each}
  </div>
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
