<script lang="ts">
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";
import { agentPrompt } from "../connect.ts";

let { class: className = "" }: { class?: string } = $props();
</script>

<div class="flex flex-col gap-2 {className}">
	<p class="text-sm text-foreground-muted">Tell your agent:</p>
	<div class="flex items-center gap-2 rounded-md bg-secondary py-1.5 pr-1.5 pl-3">
		<q class="min-w-0 flex-1 text-sm font-medium text-foreground">{agentPrompt}</q>
		<CopyButton text={agentPrompt} label="Copy what to tell your agent" />
	</div>
	<p class="text-xs text-foreground-muted">
		It needs the hatch MCP server. It makes a key on your computer, sends hatch only the public half, and writes
		<code class="font-mono text-foreground">~/.ssh/config</code> so <code class="font-mono text-foreground">ssh &lt;workspace&gt;</code> works.
	</p>
</div>
