<script lang="ts">
import { Badge } from "@sivir-ui/svelte/components/badge";
import * as Card from "@sivir-ui/svelte/components/card";
import type { Snippet } from "svelte";
import type { Tone } from "../format.ts";
import { toneVariant } from "./StateBadge.svelte";

let {
  title,
  status,
  tone,
  pulse = false,
  children,
}: { title: string; status: string; tone: Tone; pulse?: boolean; children: Snippet } = $props();
</script>

<Card.Root class="gap-0 px-5 py-4">
  <div class="flex flex-wrap items-center gap-2">
    <h3 class="text-base font-medium">{title}</h3>
    <Badge
      variant={toneVariant[tone]}
      dot
      class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {pulse
        ? '[&_[data-badge-dot]]:animate-pulse'
        : ''}"
    >
      {status}
    </Badge>
  </div>
  <div class="mt-2 flex flex-col gap-3 text-sm text-foreground-muted">
    {@render children()}
  </div>
</Card.Root>
