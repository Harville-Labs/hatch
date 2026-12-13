export function desktopStreamUrl(page: { protocol: string; host: string }, name: string): string {
	const scheme = page.protocol === "https:" ? "wss:" : "ws:";
	return `${scheme}//${page.host}/api/workspaces/${encodeURIComponent(name)}/desktop`;
}

export type StreamState = "connecting" | "connected" | "closed" | "failed";

export const streamStatus: Record<StreamState, string> = {
	connecting: "Connecting to the desktop",
	connected: "Live",
	closed: "The stream ended. The API ends each one after an hour, and when the workspace stops.",
	failed: "The desktop didn't answer. Check that the workspace is running, then reconnect.",
};
