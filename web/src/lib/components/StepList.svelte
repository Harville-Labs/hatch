<script lang="ts">
import { segments } from "../connect.ts";

let { steps, class: className = "" }: { steps: string[]; class?: string } = $props();
</script>

<ol
  class="list-decimal space-y-1 pl-4 text-sm wrap-anywhere text-foreground-muted marker:text-foreground-muted {className}"
>
  {#each steps as step (step)}
    <li>
      {#each segments(step) as segment, i (i)}{#if segment.code}<code
            class="rounded-sm bg-secondary px-1 py-px font-mono text-xs text-foreground"
          >
            {segment.text}
          </code>{:else}{segment.text}{/if}{/each}
    </li>
  {/each}
</ol>
