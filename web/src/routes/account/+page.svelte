<script lang="ts">
import { onMount } from "svelte";
import { useApp } from "#lib/app.svelte.ts";
import AccountLogins from "#lib/components/AccountLogins.svelte";
import ApiTokensSection from "#lib/components/ApiTokensSection.svelte";
import ComputersSection from "#lib/components/ComputersSection.svelte";
import CredentialsSection from "#lib/components/CredentialsSection.svelte";
import GitForges from "#lib/components/GitForges.svelte";
import ModelServers from "#lib/components/ModelServers.svelte";
import QuotaSummary from "#lib/components/QuotaSummary.svelte";

const app = useApp();

onMount(() => {
  app.refresh();
});
</script>

<svelte:head><title>Account · hatch</title></svelte:head>

<main id="main" class="mx-auto flex max-w-5xl flex-col gap-12 px-4 pt-8 pb-16 sm:px-6">
  <div>
    <h1 class="text-xl font-semibold tracking-tight">Account</h1>
    <p class="mt-0.5 text-sm text-foreground-muted">
      Logins, forges, model servers, computers, credentials and API tokens shared by all of <span
        class="font-mono text-foreground"
      >
        {app.session.user}</span
      >'s workspaces.
    </p>
  </div>
  <AccountLogins logins={app.logins} offered={app.session.options.remoteControl} now={app.now} />
  <GitForges logins={app.logins} now={app.now} />
  <ModelServers />
  <ComputersSection now={app.now} />
  <CredentialsSection />
  <ApiTokensSection now={app.now} />
  <QuotaSummary quota={app.session.quota} />
</main>
