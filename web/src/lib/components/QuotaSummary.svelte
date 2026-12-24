<script lang="ts">
import * as Card from "@sivir-ui/svelte/components/card";
import { Progress } from "@sivir-ui/svelte/components/progress";
import type { QuotaReport } from "../api.ts";
import { quotaRows } from "../format.ts";

let { quota }: { quota: QuotaReport } = $props();
const rows = $derived(quotaRows(quota));
</script>

<section aria-labelledby="quota-heading">
  <h2 id="quota-heading" class="text-lg font-semibold tracking-tight">Quota</h2>
  <p class="mt-0.5 text-sm text-foreground-muted">
    What your workspaces use. A sleeping one uses only its disk.
  </p>
  <Card.Root class="mt-4 grid grid-cols-2 gap-x-6 gap-y-4 px-5 py-4 sm:grid-cols-3 lg:grid-cols-5">
    {#each rows as row (row.label)}
      <div class="min-w-0">
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-xs text-foreground-muted">{row.label}</span>
          <span class="truncate font-mono text-xs tabular-nums">
            {row.used}<span class="text-foreground-muted">{` / ${row.limit}`}</span>
          </span>
        </div>
        <Progress
          value={row.fraction}
          max={1}
          {...{ "aria-label": `${row.label}: ${row.used} of ${row.limit} used` }}
          class="mt-2 h-1 {row.fraction >= 1 ? '[&>div]:bg-error' : '[&>div]:bg-foreground-muted'}"
        />
      </div>
    {/each}
  </Card.Root>
</section>
