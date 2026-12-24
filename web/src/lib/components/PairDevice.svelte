<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";
import type { Pairing } from "../api.ts";
import { countdown, qrPath } from "../qr.ts";
import CopyLine from "./CopyLine.svelte";

let { name, pairing, onDone }: { name: string; pairing: Pairing | undefined; onDone: () => void } =
  $props();

const qr = $derived(pairing ? qrPath(pairing.url) : undefined);
let left = $state(0);

$effect(() => {
  if (!pairing) return;
  const ends = Date.now() + pairing.expiresIn * 1000;
  left = pairing.expiresIn;
  const tick = setInterval(() => {
    left = (ends - Date.now()) / 1000;
  }, 1000);
  return () => clearInterval(tick);
});
</script>

{#if pairing && qr}
  <div class="flex flex-col gap-4 rounded-md border border-border p-4 sm:flex-row sm:items-start">
    <svg
      viewBox={`0 0 ${qr.size} ${qr.size}`}
      shape-rendering="crispEdges"
      role="img"
      aria-label="QR code of the pairing link"
      class="size-44 shrink-0 self-center rounded-sm bg-white sm:self-start"
    >
      <path d={qr.d} fill="black" />
    </svg>
    <div class="flex min-w-0 flex-1 flex-col gap-3 text-sm text-foreground-muted">
      <p>
        Scan this with the OpenCode app, or open the link in the browser to pair. It works once and
        expires in
        <span class="font-mono text-foreground" aria-live="off">{countdown(left)}</span>.
      </p>
      <div class="flex flex-wrap items-center gap-2">
        <Button
          href={pairing.url}
          target="_blank"
          rel="noopener noreferrer"
          variant="outline"
          size="sm"
          class="gap-1"
        >
          Open in this browser<ArrowUpRight class="size-3.5" aria-hidden="true" />
        </Button>
        <CopyButton text={pairing.url} label="Copy the pairing link" variant="outline" size="sm">
          Copy link
        </CopyButton>
        <Button variant="ghost" size="sm" onclick={onDone}>Done</Button>
      </div>
      <p class="text-xs">
        Anyone with this link can drive OpenCode in this workspace until it is used. Don't share it.
      </p>
    </div>
  </div>
{:else}
  <p class="text-sm text-foreground-muted">
    Pair each phone or browser once with <span class="font-medium text-foreground">
      Pair a device
    </span>. Each link works once.
  </p>
  <details class="text-sm">
    <summary class="cursor-pointer text-xs text-foreground-muted">Paired devices</summary>
    <div class="mt-2 flex flex-col gap-2 text-foreground-muted">
      <p>
        OpenCode can't list paired devices or remove one. Each stays paired until its server
        password changes. To sign every device out, change it; Remote Control restarts with the new
        one.
      </p>
      <CopyLine
        text={`ssh ${name} opencode service set password "$(openssl rand -hex 24)"`}
        label="Copy the command"
        kind="url"
      />
    </div>
  </details>
{/if}
