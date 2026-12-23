export function desktopStreamUrl(page: { protocol: string; host: string }, name: string): string {
  const scheme = page.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${page.host}/api/workspaces/${encodeURIComponent(name)}/desktop`;
}

export type StreamState = "connecting" | "connected" | "closed" | "failed";

export const streamStatus: Record<StreamState, string> = {
  connecting: "Connecting to the desktop",
  connected: "Live",
  closed:
    "The stream ended. The API ends each one after an hour, and it closes when the workspace stops.",
  failed: "The desktop didn't answer. Check that the workspace is running, then reconnect.",
};

export const reconnectDelayMs = 1000;
const steadyMs = 30_000;
const maxQuickDrops = 3;
const apiLimitMs = 59 * 60_000;

export type Drop = { reconnect: boolean; quickDrops: number };

export function afterDrop(liveMs: number, quickDrops: number): Drop {
  if (liveMs >= apiLimitMs) return { reconnect: false, quickDrops: 0 };
  const quick = liveMs < steadyMs ? quickDrops + 1 : 0;
  return { reconnect: quick <= maxQuickDrops, quickDrops: quick };
}
