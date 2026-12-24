<script lang="ts" module>
import type { BadgeVariant } from "@sivir-ui/svelte/components/badge";
import type { Tone } from "../format.ts";

export const toneVariant: Record<Tone, BadgeVariant> = {
  success: "success",
  info: "info",
  neutral: "secondary",
  danger: "error",
};
</script>

<script lang="ts">
import { Badge } from "@sivir-ui/svelte/components/badge";
import type { WorkspaceState } from "../api.ts";
import { stateLabel, stateTone } from "../format.ts";

let { state }: { state: WorkspaceState } = $props();
</script>

<Badge
  variant={toneVariant[stateTone[state]]}
  dot
  class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {state ===
  'starting'
    ? '[&_[data-badge-dot]]:animate-pulse'
    : ''}"
>
  {stateLabel[state]}
</Badge>
