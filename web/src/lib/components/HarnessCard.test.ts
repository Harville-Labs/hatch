import { render } from "svelte/server";
import { expect, test } from "vitest";
import type { SignIn } from "../api.ts";
import { Logins } from "../logins.svelte.ts";
import HarnessCard from "./HarnessCard.svelte";

function card(signIn: Partial<SignIn>): string {
  return render(HarnessCard, {
    props: {
      name: "dev",
      workspaceState: "running",
      harness: "claude",
      reported: "failed",
      signIn: {
        harness: "claude",
        signedIn: "yes",
        shared: false,
        web: true,
        remoteControl: "failed",
        ...signIn,
      },
      signIns: undefined,
      logins: new Logins(),
      onSignOut: () => {},
      onReconnect: async () => {},
    },
  }).body.replace(/<!--.*?-->/g, "");
}

test("a failed harness shows what it said before it stopped", () => {
  const body = card({ remoteControlMessage: "Error: connect ECONNREFUSED 127.0.0.1:9" });
  expect(body).toContain("Why the last try stopped:");
  expect(body).toContain("Error: connect ECONNREFUSED 127.0.0.1:9");
});

test("a failed harness without a message shows only where its log is", () => {
  const body = card({});
  expect(body).toContain("keeps stopping before it connects");
  expect(body).not.toContain("the last try stopped");
});

test("a message shows as text, not markup", () => {
  expect(card({ remoteControlMessage: "Error: <img src=x>" })).not.toContain("<img");
});

test("a connected harness shows no message", () => {
  expect(card({ remoteControl: "connected", remoteControlMessage: "Error: old" })).not.toContain(
    "Error: old",
  );
});
