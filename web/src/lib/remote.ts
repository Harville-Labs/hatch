import type { SignIn, WorkspaceState } from "./api.ts";
import {
  harnessApp,
  harnessLabel,
  harnessNamesEachSession,
  isRemoteControlState,
  signInUrl,
} from "./harnesses.ts";

export type ProgressStep = { id: string; label: string };

export type Progress =
  | { kind: "asleep" }
  | { kind: "steps"; steps: ProgressStep[]; current: number; failed: boolean; summary: string };

function steps(install: string): ProgressStep[] {
  return [
    { id: "start", label: "Workspace running" },
    { id: "install", label: install },
    { id: "signin", label: "Signed in" },
    { id: "connect", label: "Connected" },
  ];
}

export function progress(
  harness: string,
  workspace: WorkspaceState,
  state: string | undefined,
): Progress {
  if (workspace === "suspended" || workspace === "expired") return { kind: "asleep" };
  const label = harnessLabel(harness);
  const at = (
    current: number,
    summary: string,
    failed = false,
    install = "Installed",
  ): Progress => ({
    kind: "steps",
    steps: steps(install),
    current,
    failed,
    summary,
  });
  if (!isRemoteControlState(state)) return at(0, "Waiting for the workspace to start.");
  switch (state) {
    case "installing":
      return at(1, `Installing ${label} in the workspace.`, false, "Installing");
    case "install-failed":
      return at(1, `${label} couldn't be installed after 5 tries.`, true, "Install failed");
    case "waiting-login":
      return at(2, `Sign in to ${label} to connect.`);
    case "starting":
      return at(3, `Signed in. ${label} is connecting.`);
    case "connected":
      return at(4, "Connected.");
    case "failed":
      return at(3, `${label} Remote Control keeps stopping before it connects.`, true);
  }
}

export type SignInDestination = "account" | "workspace" | "ssh";

export function signInDestination(signIn: Pick<SignIn, "shared" | "web">): SignInDestination {
  if (signIn.shared) return "account";
  return signIn.web ? "workspace" : "ssh";
}

export type OpenLink = { href: string; label: string; lookFor?: string };

export function openLink(
  signIn: Pick<
    SignIn,
    "harness" | "remoteControl" | "remoteControlUrl" | "remoteControlName" | "app"
  >,
  workspace: string,
): OpenLink | null {
  if (signIn.remoteControl !== "connected") return null;
  const href = signInUrl(signIn.remoteControlUrl) ?? signInUrl(signIn.app);
  const app = harnessApp(signIn.harness);
  if (href === undefined || app === undefined) return null;
  return {
    href,
    label: app === "Claude" ? "Open in Claude" : `Open ${app}`,
    lookFor:
      signIn.remoteControlName ?? (harnessNamesEachSession(signIn.harness) ? undefined : workspace),
  };
}
