<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { describeUpdated } from "../format.ts";
import { loginStatus, remoteControlChoices } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import ProviderCard from "./ProviderCard.svelte";
import SignInSteps from "./SignInSteps.svelte";

let { logins, offered, now }: { logins: Logins; offered: string[] | undefined; now: Date } =
  $props();

let confirmation = $state<Confirmation | null>(null);

const harnesses = $derived(remoteControlChoices(offered));
const claude = $derived(logins.flow("claude"));
const claudeController = $derived(logins.controller("claude"));

function confirmSignOut() {
  const controller = claudeController;
  if (!controller) return;
  confirmation = {
    title: "Unlink Claude?",
    description:
      "All your workspaces lose this Claude login, and Claude Remote Control stops in each of them. You can link it again here.",
    action: "Unlink",
    pendingLabel: "Unlinking",
    run: async () => {
      await controller.end();
      const error = logins.flow("claude")?.error;
      if (error) throw new Error(error);
    },
  };
}
</script>

<section id="logins" aria-labelledby="logins-heading" class="scroll-mt-6">
  <h2 id="logins-heading" class="text-lg font-semibold tracking-tight">Agent logins</h2>
  <p class="mt-0.5 max-w-2xl text-sm text-foreground-muted">
    How each agent app signs in to your workspaces. hatch never shows a code or a token back.
  </p>

  <div class="mt-4 grid gap-4 md:grid-cols-2">
    {#if harnesses.includes("claude")}
      {#if !logins.settled}
        <Skeleton class="h-32 w-full" />
      {:else if claude && claudeController}
        {@const status = loginStatus[claude.login.state]}
        <ProviderCard
          title="Claude"
          status={status.label}
          tone={status.tone}
          pulse={claude.polling}
        >
          <p>
            Link it once. Every workspace with Claude Remote Control signs in with it, running ones
            within about 30 seconds.
          </p>
          {#if claude.login.state === "loggedIn"}
            <div class="flex items-center justify-between gap-3">
              <span class="text-xs">{describeUpdated(claude.login.updatedAt, now)}</span>
              <Button variant="outline" size="sm" onclick={confirmSignOut}>Unlink</Button>
            </div>
          {:else}
            <SignInSteps id="login-claude" flow={claude} controller={claudeController} />
          {/if}
        </ProviderCard>
      {:else}
        <ProviderCard title="Claude" status="per workspace" tone="neutral">
          <p>
            This hatch doesn't share logins, so Claude signs in once in each workspace, from its
            page.
          </p>
        </ProviderCard>
      {/if}
    {/if}
    {#if harnesses.includes("codex")}
      <ProviderCard title="Codex" status="per workspace" tone="neutral">
        <p>
          Signs in once in each workspace, from that workspace's page. OpenAI doesn't allow copying
          a Codex login between machines, so hatch can't share one.
        </p>
      </ProviderCard>
    {/if}
    {#if harnesses.includes("t3")}
      <ProviderCard title="T3 Code" status="uses Claude or Codex" tone="neutral">
        <p>
          T3 Code drives Claude or Codex, so it uses their logins. Each workspace also approves one
          T3 code, from its page.
        </p>
      </ProviderCard>
    {/if}
    {#if harnesses.includes("opencode")}
      <ProviderCard title="OpenCode" status="model servers" tone="neutral">
        <p>
          Uses the <a href="#model-servers" class="text-foreground underline underline-offset-2">
            model servers
          </a> you add below, or a provider key you set under Credentials, in every workspace. A
          sign-in to a hosted provider happens over SSH in each workspace.
        </p>
      </ProviderCard>
    {/if}
    {#if harnesses.includes("antigravity")}
      <ProviderCard title="Antigravity" status="per workspace" tone="neutral">
        <p>
          Signs in with your Google account once in each workspace, from that workspace's page.
          hatch doesn't copy an Antigravity login between machines.
        </p>
      </ProviderCard>
    {/if}
    {#if harnesses.includes("scuttle")}
      <ProviderCard title="Scuttle" status="uses Claude, Codex and others" tone="neutral">
        <p>
          Scuttle drives the agents signed in in the workspace. Each workspace also approves one
          pairing code, from its page, and then shows up in Scuttle on every device.
        </p>
      </ProviderCard>
    {/if}
  </div>
</section>

<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
