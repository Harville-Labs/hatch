<script lang="ts">
import type RFB from "@novnc/novnc";
import { Button } from "@sivir-ui/svelte/components/button";
import { Switch } from "@sivir-ui/svelte/components/switch";
import { untrack } from "svelte";
import {
  afterDrop,
  desktopStreamUrl,
  reconnectDelayMs,
  type StreamState,
  streamStatus,
} from "../desktop.ts";

let { name }: { name: string } = $props();

let screen = $state<HTMLDivElement>();
let rfb = $state<RFB | null>(null);
let stream = $state<StreamState>("connecting");
let control = $state(false);

let unmounted = false;
let liveSince = 0;
let quickDrops = 0;
let reopening = false;

async function connect() {
  rfb?.disconnect();
  rfb = null;
  stream = "connecting";
  const client = await import("@novnc/novnc").catch(() => undefined);
  if (unmounted || screen === undefined) return;
  if (client === undefined) {
    stream = "failed";
    return;
  }
  const next = new client.default(screen, desktopStreamUrl(window.location, name), {
    shared: true,
  });
  next.scaleViewport = true;
  next.viewOnly = !control;
  next.focusOnClick = control;
  next.background = "transparent";
  next.addEventListener("connect", () => {
    stream = "connected";
    liveSince = Date.now();
    reopening = false;
  });
  next.addEventListener("disconnect", () => {
    if (unmounted || rfb !== next) return;
    rfb = null;
    const live = stream === "connected";
    if (!live && !reopening) {
      stream = "failed";
      return;
    }
    const drop = afterDrop(live ? Date.now() - liveSince : 0, quickDrops);
    quickDrops = drop.quickDrops;
    if (!drop.reconnect) {
      reopening = false;
      stream = live ? "closed" : "failed";
      return;
    }
    reopening = true;
    stream = "connecting";
    setTimeout(() => {
      if (!unmounted && rfb === null) connect();
    }, reconnectDelayMs * Math.max(1, quickDrops));
  });
  rfb = next;
}

function reconnect() {
  quickDrops = 0;
  reopening = false;
  connect();
}

$effect(() => {
  if (screen === undefined) return;
  untrack(connect);
  return () => {
    unmounted = true;
    rfb?.disconnect();
  };
});

$effect(() => {
  if (rfb === null) return;
  rfb.viewOnly = !control;
  rfb.focusOnClick = control;
  if (control) rfb.focus();
});
</script>

<div class="flex min-w-0 flex-col gap-3 px-5 py-5">
  <div class="flex flex-wrap items-center gap-3">
    <p class="mr-auto text-xs text-foreground-muted" aria-live="polite">
      <span class={stream === "connected" ? "font-medium text-success" : ""}>
        {streamStatus[stream]}
      </span>
      {#if stream === "connected"}
        · {control ? "Your mouse and keyboard reach the desktop." : "View only."}
      {/if}
    </p>
    <Switch bind:checked={control} label="Take control" />
    {#if stream === "closed" || stream === "failed"}
      <Button variant="outline" size="sm" onclick={reconnect}>Reconnect</Button>
    {/if}
  </div>
  <div
    bind:this={screen}
    class="aspect-video w-full overflow-hidden rounded-lg border border-border bg-black {control
      ? 'ring-2 ring-primary'
      : ''}"
  ></div>
</div>
