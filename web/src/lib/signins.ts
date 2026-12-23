import type { SignIn } from "./api.ts";
import type { Tone } from "./format.ts";
import { harnessLabel } from "./harnesses.ts";

export type SignInStatus = { label: string; tone: Tone; detail: string };

export function signInStatus(signIn: SignIn): SignInStatus {
  const label = harnessLabel(signIn.harness);
  if (signIn.login?.state === "pending") {
    return {
      label: "signing in",
      tone: "info",
      detail: `Waiting for you to approve the ${label} sign-in.`,
    };
  }
  switch (signIn.signedIn) {
    case "yes":
      return {
        label: "signed in",
        tone: "success",
        detail: signIn.shared
          ? `Your shared ${label} login signs in every workspace of yours.`
          : signIn.harness === "opencode"
          ? "OpenCode has a model provider: a model server or provider key from the Account page, or an opencode auth login."
          : `This workspace holds a ${label} login.`,
      };
    case "no":
      return {
        label: "not signed in",
        tone: signIn.login?.state === "failed" ? "danger" : "neutral",
        detail: signIn.login?.message ?? `Remote Control waits until ${label} is signed in.`,
      };
    default:
      return {
        label: "can't verify",
        tone: "neutral",
        detail: `hatch couldn't check the ${label} login in this workspace. It may still work; open the workspace over SSH to check.`,
      };
  }
}

export function signInPending(signIns: SignIn[]): boolean {
  return signIns.some(
    (s) =>
      s.login?.state === "pending" ||
      s.remoteControl === "installing" ||
      s.remoteControl === "starting" ||
      (s.signedIn === "yes" && s.remoteControl === "waiting-login"),
  );
}
