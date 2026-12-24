<script lang="ts">
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Badge } from "@sivir-ui/svelte/components/badge";
import * as Card from "@sivir-ui/svelte/components/card";
import type { Workspace } from "../api.ts";
import { setupStatus } from "../setup.ts";
import CopyLine from "./CopyLine.svelte";
import { toneVariant } from "./StateBadge.svelte";

let { workspace }: { workspace: Workspace } = $props();

const status = $derived(setupStatus(workspace));
const folder = $derived(workspace.repoDir ? `~/work/${workspace.repoDir}` : "~/work");
const waiting = $derived(
  workspace.state === "running"
    ? "Waiting for the workspace to report."
    : "Runs when the workspace starts.",
);
</script>

<Card.Root class="mt-4 gap-0 px-5 py-4">
  <dl class="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-[auto_1fr]">
    {#if workspace.repo}
      <dt class="text-foreground-muted">Repository</dt>
      <dd class="min-w-0 truncate font-mono text-xs leading-5" title={workspace.repo}>
        {workspace.repo}{#if workspace.branch}<span class="text-foreground-muted">
            at
          </span>{workspace.branch}{/if}
      </dd>
      <dt class="text-foreground-muted">Folder</dt>
      <dd class="font-mono text-xs leading-5">{folder}</dd>
    {/if}
    {#if workspace.setup}
      <dt class="text-foreground-muted">Setup command</dt>
      <dd class="min-w-0 font-mono text-xs leading-5 wrap-anywhere">{workspace.setup}</dd>
    {/if}
    <dt class="text-foreground-muted">Status</dt>
    <dd>
      {#if status}
        <Badge
          variant={toneVariant[status.tone]}
          dot
          class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {status.tone ===
          'info'
            ? '[&_[data-badge-dot]]:animate-pulse'
            : ''}"
        >
          {status.label}
        </Badge>
      {:else}
        <span class="text-xs text-foreground-muted">{waiting}</span>
      {/if}
    </dd>
  </dl>
  {#if status?.tone === "danger"}
    <Alert.Root variant="error" class="mt-4">
      <Alert.Description class="flex flex-col gap-2 text-sm text-foreground">
        <span>
          {status.state === "clone-failed"
            ? "hatch couldn't clone the repository. A private one needs GitHub or GitLab linked on your Account page."
            : "The setup command failed."}
          Its output is in the log below and in
          <code class="font-mono">~/.local/state/hatch/setup.log</code>. To try again, sleep and
          wake the workspace, or run this over SSH:
        </span>
        <CopyLine text="hatch-setup" label="Copy the command" kind="url" />
        {#if status.state === "clone-failed"}
          <a href="/account" class="font-medium underline underline-offset-2">
            Link GitHub or GitLab
          </a>
        {/if}
      </Alert.Description>
    </Alert.Root>
  {/if}
</Card.Root>
