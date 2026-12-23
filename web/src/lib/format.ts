import type { QuotaReport, Size, Workspace, WorkspaceState } from "./api.ts";

const decimalSuffixes: Record<string, number> = {
  n: 1e-9,
  u: 1e-6,
  m: 1e-3,
  "": 1,
  k: 1e3,
  M: 1e6,
  G: 1e9,
  T: 1e12,
  P: 1e15,
  E: 1e18,
};

const binarySuffixes: Record<string, number> = {
  Ki: 2 ** 10,
  Mi: 2 ** 20,
  Gi: 2 ** 30,
  Ti: 2 ** 40,
  Pi: 2 ** 50,
  Ei: 2 ** 60,
};

const quantityPattern = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)([a-zA-Z]*)$/;

export function parseQuantity(quantity: string): number | undefined {
  const match = quantityPattern.exec(quantity.trim());
  if (!match) return undefined;
  const [, number = "", suffix = ""] = match;
  const multiplier = binarySuffixes[suffix] ?? decimalSuffixes[suffix];
  return multiplier === undefined ? undefined : Number(number) * multiplier;
}

function trimmed(value: number): string {
  return Number(value.toFixed(value < 10 ? 2 : 1)).toString();
}

export function formatCPU(quantity: string): string {
  const cores = parseQuantity(quantity);
  return cores === undefined ? quantity : trimmed(cores);
}

const byteUnits = ["Ki", "Mi", "Gi", "Ti", "Pi"] as const;

export function formatBytes(quantity: string): string {
  const bytes = parseQuantity(quantity);
  if (bytes === undefined) return quantity;
  if (bytes < 1024) return `${trimmed(bytes)}B`;
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < byteUnits.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${trimmed(value)}${byteUnits[unit]}`;
}

export type QuotaRow = {
  label: string;
  used: string;
  limit: string;
  fraction: number;
};

function fraction(used: number | undefined, limit: number | undefined): number {
  if (used === undefined || limit === undefined || limit <= 0) return used ? 1 : 0;
  return Math.min(used / limit, 1);
}

export function quotaRows({ quota, used }: QuotaReport): QuotaRow[] {
  const rows: QuotaRow[] = [
    {
      label: "Workspaces",
      used: String(used.workspaces),
      limit: String(quota.workspaces),
      fraction: fraction(used.workspaces, quota.workspaces),
    },
    {
      label: "CPU",
      used: formatCPU(used.cpu),
      limit: formatCPU(quota.cpu),
      fraction: fraction(parseQuantity(used.cpu), parseQuantity(quota.cpu)),
    },
    {
      label: "Memory",
      used: formatBytes(used.memory),
      limit: formatBytes(quota.memory),
      fraction: fraction(parseQuantity(used.memory), parseQuantity(quota.memory)),
    },
    {
      label: "Disk",
      used: formatBytes(used.storage),
      limit: formatBytes(quota.storage),
      fraction: fraction(parseQuantity(used.storage), parseQuantity(quota.storage)),
    },
  ];
  if (quota.gpu > 0 || used.gpu > 0) {
    rows.push({
      label: "GPU",
      used: String(used.gpu),
      limit: String(quota.gpu),
      fraction: fraction(used.gpu, quota.gpu),
    });
  }
  return rows;
}

function gpuSuffix(gpu: number | undefined): string {
  if (!gpu) return "";
  return gpu === 1 ? ", 1 GPU" : `, ${gpu} GPUs`;
}

export function describeSize(size: Size): string {
  return `${size.name}: ${formatCPU(size.cpu)} CPU, ${formatBytes(size.memory)} memory${gpuSuffix(size.gpu)}`;
}

export function describeLimits(workspace: Pick<Workspace, "limits" | "gpu">): string {
  return `${formatCPU(workspace.limits.cpu)} CPU, ${formatBytes(workspace.limits.memory)} memory${gpuSuffix(workspace.gpu)}`;
}

export function span(ms: number): string {
  const minutes = Math.round(ms / 60_000);
  if (minutes < 1) return "less than a minute";
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return minutes % 60 ? `${hours}h ${minutes % 60}m` : `${hours}h`;
  return `${Math.round(hours / 24)}d`;
}

export function ago(label: string, at: string | undefined, now: Date): string | undefined {
  if (at === undefined) return undefined;
  const ms = now.getTime() - new Date(at).getTime();
  return Number.isNaN(ms) ? undefined : `${label} ${span(Math.max(ms, 0))} ago`;
}

export function expiry(at: string | undefined, now: Date): { text?: string; past: boolean } {
  if (at === undefined) return { past: false };
  const left = new Date(at).getTime() - now.getTime();
  if (Number.isNaN(left)) return { past: false };
  if (left <= 0) return { text: `Expired ${span(-left)} ago`, past: true };
  return { text: `Expires in ${span(left)}`, past: false };
}

export function describeExpiry(expiresAt: string | undefined, now: Date): string {
  if (!expiresAt) return "No expiry";
  const left = new Date(expiresAt).getTime() - now.getTime();
  if (Number.isNaN(left)) return expiresAt;
  if (left <= 0) return `Stopped ${span(-left)} ago`;
  return `Stops in ${span(left)}`;
}

export const stateLabel: Record<WorkspaceState, string> = {
  running: "running",
  starting: "starting",
  suspended: "asleep",
  expired: "expired",
};

const sinceVerb: Partial<Record<WorkspaceState, string>> = {
  running: "Running",
  suspended: "Asleep",
};

export function describeSince(
  workspace: Pick<Workspace, "state" | "since">,
  now: Date,
): string | null {
  const verb = sinceVerb[workspace.state];
  if (!verb || !workspace.since) return null;
  const ago = now.getTime() - new Date(workspace.since).getTime();
  if (Number.isNaN(ago)) return null;
  return `${verb} for ${span(Math.max(ago, 0))}`;
}

const useLabels: Record<string, string> = {
  ssh: "SSH",
  process: "a process",
  "remote-control": "Remote Control",
  task: "a task",
};

export function describeInUse(workspace: Pick<Workspace, "state" | "inUse">): string | null {
  const labels = (workspace.inUse ?? []).flatMap((use) => useLabels[use] ?? []);
  if (workspace.state !== "running" || labels.length === 0) return null;
  return `In use by ${labels.join(", ")}`;
}

export function describeImage(
  workspace: Pick<Workspace, "followsDefault" | "updatePending">,
): string {
  const policy = workspace.followsDefault ? "Default (latest release)" : "Pinned";
  if (!workspace.updatePending) return policy;
  return `${policy}. Update pending: it moves to the new image at its next start, or once nobody has used it for a while`;
}

export function describeUpdated(at: string | undefined, now: Date): string {
  if (!at) return "Never signed in";
  const ago = now.getTime() - new Date(at).getTime();
  if (Number.isNaN(ago)) return at;
  return `Changed ${span(Math.max(ago, 0))} ago`;
}

export function needsTag(image: string): boolean {
  if (image.includes("@")) return false;
  const lastSegment = image.slice(image.lastIndexOf("/") + 1);
  return !lastSegment.includes(":");
}

export function imageSuggestion(allowed: string): string {
  return needsTag(allowed) ? `${allowed}:` : allowed;
}

export type Tone = "success" | "info" | "neutral" | "danger";

export const stateTone: Record<WorkspaceState, Tone> = {
  running: "success",
  starting: "info",
  suspended: "neutral",
  expired: "danger",
};

export function anyStarting(workspaces: Workspace[]): boolean {
  return workspaces.some((w) => w.state === "starting");
}
export type SignInProblem = "failed" | "unmapped";

export function signInProblem(params: Pick<URLSearchParams, "get">): SignInProblem | null {
  const value = params.get("signin");
  return value === "failed" || value === "unmapped" ? value : null;
}
