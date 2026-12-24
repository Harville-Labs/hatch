<script lang="ts">
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";

let { text, label, kind }: { text: string; label: string; kind: "prompt" | "url" } = $props();
</script>

<div class="flex items-center gap-2 rounded-md bg-secondary py-1.5 pr-1.5 pl-3">
  {#if kind === "prompt"}
    <q class="min-w-0 flex-1 text-sm font-medium text-foreground">{text}</q>
  {:else}
    <code class="min-w-0 flex-1 font-mono text-sm wrap-anywhere text-foreground">{text}</code>
  {/if}
  <CopyButton {text} {label} />
</div>
