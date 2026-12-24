<script lang="ts">
import * as Collapsible from "@sivir-ui/svelte/components/collapsible";
import type { CreateFields } from "../create.ts";
import TextField from "./TextField.svelte";

let { fields = $bindable() }: { fields: CreateFields } = $props();

const summary = $derived(
  [fields.repo.trim() || "none", fields.branch.trim(), fields.setup.trim() && "setup command"]
    .filter(Boolean)
    .join(" · "),
);
</script>

<Collapsible.Root open={fields.repo !== "" || fields.setup !== ""}>
  <Collapsible.Trigger class="hover:no-underline">
    <span class="font-medium text-foreground">Repository</span>
    <span class="min-w-0 truncate font-mono text-xs font-normal text-foreground-muted">
      {summary}
    </span>
  </Collapsible.Trigger>
  <Collapsible.Content class="[&>div]:p-0">
    <div class="grid gap-x-4 gap-y-5 pt-4 sm:grid-cols-2">
      <div class="sm:col-span-2">
        <TextField
          id="ws-repo"
          bind:value={fields.repo}
          placeholder="https://github.com/org/app.git"
          inputmode="url"
        >
          {#snippet label()}Clone <span class="font-normal text-foreground-muted">
              (optional)
            </span>{/snippet}
          {#snippet hint()}
            Cloned into <code class="font-mono text-foreground">~/work</code> when it first starts.
            A private one uses the GitHub or GitLab account linked on your
            <a href="/account" class="underline underline-offset-2">Account</a>.
          {/snippet}
        </TextField>
      </div>
      <TextField
        id="ws-branch"
        bind:value={fields.branch}
        placeholder="main"
        disabled={fields.repo.trim() === ""}
      >
        {#snippet label()}Branch <span class="font-normal text-foreground-muted">
            (optional)
          </span>{/snippet}
        {#snippet hint()}Empty checks out the default branch.{/snippet}
      </TextField>
      <TextField id="ws-setup" bind:value={fields.setup} placeholder="npm ci">
        {#snippet label()}Setup command <span class="font-normal text-foreground-muted">
            (optional)
          </span>{/snippet}
        {#snippet hint()}Runs once in the clone, as you. Its output is in the workspace's log.{/snippet}
      </TextField>
    </div>
  </Collapsible.Content>
</Collapsible.Root>
