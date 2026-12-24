<script lang="ts">
import { useApp } from "../app.svelte.ts";
import { agentPrompt } from "../connect.ts";
import CopyLine from "./CopyLine.svelte";

let { class: className = "" }: { class?: string } = $props();

const app = useApp();
</script>

<div class="flex flex-col gap-4 {className}">
  <div class="flex flex-col gap-2">
    <p class="text-sm text-foreground-muted">Tell your agent:</p>
    <CopyLine kind="prompt" text={agentPrompt} label="Copy what to tell your agent" />
  </div>
  <div class="flex flex-col gap-2">
    <p class="text-sm text-foreground-muted">
      It needs the hatch MCP server. Add it to your agent once:
    </p>
    <CopyLine kind="url" text={app.session.mcpUrl} label="Copy the MCP server URL" />
  </div>
  <p class="text-xs text-foreground-muted">
    Your agent makes a key on your computer, sends hatch only the public half, and writes
    <code class="font-mono text-foreground">~/.ssh/config</code> so
    <code class="font-mono text-foreground">ssh &lt;workspace&gt;</code> works.
  </p>
</div>
