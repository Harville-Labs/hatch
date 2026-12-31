<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import { TaskSteps } from "@sivir-ui/svelte/components/task-steps";
import type { SignIn, WorkspaceState } from "../api.ts";
import {
  harnessApp,
  harnessLabel,
  isRemoteControlState,
  remoteControlStatus,
  sshSignIn,
} from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import { canReconnect } from "../reconnect.ts";
import { openLink, progress, signInDestination } from "../remote.ts";
import type { WorkspaceSignIns } from "../signins.svelte.ts";
import { signInStatus } from "../signins.ts";
import DeviceSignIn from "./DeviceSignIn.svelte";
import ErrorNotice from "./ErrorNotice.svelte";
import PairDevice from "./PairDevice.svelte";
import SignInSteps from "./SignInSteps.svelte";
import { toneVariant } from "./StateBadge.svelte";
import StepList from "./StepList.svelte";

let {
  name,
  workspaceState,
  harness,
  reported,
  signIn,
  signIns,
  logins,
  onSignOut,
  onReconnect,
}: {
  name: string;
  workspaceState: WorkspaceState;
  harness: string;
  reported: string | undefined;
  signIn: SignIn | undefined;
  signIns: WorkspaceSignIns | undefined;
  logins: Logins;
  onSignOut: (signIn: SignIn) => void;
  onReconnect: (harness: string) => Promise<void>;
} = $props();

const label = $derived(harnessLabel(harness));
const state = $derived(signIn?.remoteControl ?? reported);
const shown = $derived(progress(harness, workspaceState, state));
const badge = $derived(
  shown.kind === "asleep"
    ? { label: "asleep", tone: "neutral" as const }
    : isRemoteControlState(state)
    ? remoteControlStatus[state]
    : { label: "waiting", tone: "neutral" as const },
);
const link = $derived(signIn ? openLink(signIn, name) : null);
const destination = $derived(signIn ? signInDestination(signIn) : null);
const needsSignIn = $derived(state === "waiting-login" && signIn !== undefined);
const pending = $derived(signIn?.login?.state === "pending");
const shared = $derived(logins.flow(harness));
const sharedController = $derived(logins.controller(harness));
const failure = $derived(signIns?.failures[harness] ?? "");
const pairs = $derived(state === "connected" && signIn?.pairs === true && signIns !== undefined);
</script>

<li
  class="grid gap-x-8 gap-y-4 px-5 py-4 md:grid-cols-[minmax(0,1fr)_14rem]"
  aria-label={`${label} Remote Control`}
>
  <div class="flex min-w-0 flex-col gap-3">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
      <h3 class="text-base font-medium">{label}</h3>
      <Badge
        variant={toneVariant[badge.tone]}
        dot
        class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {state ===
          'starting' || state === 'installing'
          ? '[&_[data-badge-dot]]:animate-pulse'
          : ''}"
      >
        {badge.label}
      </Badge>
      <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
        {#if link}
          <Button
            href={link.href}
            target="_blank"
            rel="noopener noreferrer"
            size="sm"
            class="gap-1 max-sm:h-11"
          >
            {link.label}<ArrowUpRight class="size-3.5" aria-hidden="true" />
          </Button>
        {:else if pairs && !signIns?.pairings[harness]}
          <Button
            size="sm"
            class="max-sm:h-11"
            loading={signIns?.busy[harness] === "pair"}
            loadingLabel="Asking OpenCode"
            onclick={() => signIns?.pair(harness)}
          >
            Pair a device
          </Button>
        {:else if state === "install-failed" && signIn && signIns}
          <Button
            size="sm"
            class="max-sm:h-11"
            loading={signIns.busy[harness] === "retry"}
            loadingLabel="Retrying"
            onclick={() => signIns?.retryInstall(harness)}
          >
            Retry install
          </Button>
        {:else if needsSignIn && destination === "workspace" && !pending && signIn}
          <Button
            size="sm"
            class="max-sm:h-11"
            loading={signIns?.busy[harness] === "start"}
            loadingLabel="Starting"
            onclick={() => signIns?.signIn(harness)}
          >
            {signIn.login?.state === "failed" ? "Sign in again" : `Sign in to ${label}`}
          </Button>
        {/if}
        {#if signIns && canReconnect(state)}
          <Button
            variant="outline"
            size="sm"
            class="max-sm:h-11"
            aria-label={`Reconnect ${label}`}
            loading={signIns.busy[harness] === "reconnect"}
            loadingLabel="Reconnecting"
            onclick={() => onReconnect(harness)}
          >
            Reconnect
          </Button>
        {/if}
        {#if signIn && signIn.signedIn === "yes" && signIn.web && !signIn.shared && (state === "connected" || state === "failed")}
          <Button
            variant="ghost"
            size="sm"
            class="text-foreground-muted max-sm:h-11"
            onclick={() => onSignOut(signIn)}
          >
            Sign out
          </Button>
        {/if}
      </div>
    </div>

    {#if shown.kind === "asleep"}
      <p class="text-sm text-foreground-muted">
        The workspace is asleep. Wake it and {label} connects again by itself.
      </p>
    {:else if shown.failed}
      <Alert.Root variant="warning">
        <Alert.Description class="text-sm text-foreground">
          {shown.summary}
          {#if state === "install-failed"}
            The installer's output is in
            <span class="rounded-sm bg-secondary px-1 py-px font-mono text-xs">
              ~/.local/state/hatch/remote-control-{harness}.log
            </span>.
          {:else}
            <a
              href={`/workspaces/${encodeURIComponent(name)}#logs`}
              class="font-medium underline underline-offset-2"
            >
              See Logs
            </a>
            {#if signIn?.remoteControlMessage}
              <span class="mt-2 block">Why the last try stopped:</span>
              <code
                class="mt-1 block rounded-sm bg-secondary px-2 py-1 font-mono text-xs wrap-anywhere"
              >
                {signIn.remoteControlMessage}
              </code>
            {/if}
          {/if}
        </Alert.Description>
      </Alert.Root>
    {:else if link && link.lookFor === undefined}
      <p class="text-sm text-foreground-muted">
        In {harnessApp(harness)}, pick this workspace's CLI session from the instance switcher. It
        gets a new name each time it starts again.
      </p>
    {:else if link}
      <p class="text-sm text-foreground-muted">
        In {harnessApp(harness)}, pick
        <span class="rounded-sm bg-secondary px-1 py-px font-mono text-xs text-foreground">
          {link.lookFor}
        </span>
        {harness === "codex" ? "as the machine." : "from your environments."}
      </p>
    {:else if state === "connected" && harness === "scuttle"}
      <p class="text-sm text-foreground-muted">
        In Scuttle, pick
        <span class="rounded-sm bg-secondary px-1 py-px font-mono text-xs text-foreground">
          {signIn?.remoteControlName ?? name}
        </span>
        from your environments. Every device signed in to the same Scuttle account lists it.
      </p>
    {:else if pairs && signIns}
      <PairDevice
        {name}
        pairing={signIns.pairings[harness]}
        onDone={() => signIns?.clearPairing(harness)}
      />
    {:else if needsSignIn && signIn}
      {#if destination === "account"}
        {#if shared && sharedController && shared.login.state !== "loggedIn"}
          <p class="text-sm text-foreground-muted">
            Claude uses the login you link once on your
            <a href="/account" class="font-medium text-foreground underline underline-offset-2">
              Account
            </a>. Link it here and every workspace of yours signs in.
          </p>
          <SignInSteps
            id={`${name}-shared-${harness}`}
            flow={shared}
            controller={sharedController}
          />
        {:else}
          <p class="text-sm text-foreground-muted">
            Your linked {label} login reaches this workspace within about 30 seconds. Manage it on
            your
            <a href="/account" class="font-medium text-foreground underline underline-offset-2">
              Account
            </a>.
          </p>
        {/if}
      {:else if destination === "workspace"}
        {#if pending && signIns}
          <DeviceSignIn {name} {signIn} {signIns} />
        {:else}
          <p class="text-sm text-foreground-muted">
            {signIn.login?.message ?? `${label} signs in once in this workspace.`}
            {harness === "codex"
              ? " Turn on device code sign-in in your ChatGPT security settings first."
              : ""}
          </p>
          <details class="text-sm">
            <summary class="cursor-pointer text-xs text-foreground-muted">
              Or sign in over SSH
            </summary>
            <StepList class="mt-2" steps={sshSignIn(harness, name)} />
          </details>
        {/if}
      {:else}
        <p class="text-sm text-foreground-muted">{label} signs in over SSH:</p>
        <StepList steps={sshSignIn(harness, name)} />
      {/if}
    {:else if signIn?.signedIn === "unknown"}
      <p class="text-sm text-foreground-muted">{signInStatus(signIn).detail}</p>
    {:else}
      <p class="text-sm text-foreground-muted">{shown.summary}</p>
    {/if}

    {#if failure}
      <ErrorNotice message={failure} />
    {/if}
  </div>

  {#if shown.kind === "steps"}
    <TaskSteps
      steps={shown.steps}
      current={shown.current}
      failed={shown.failed}
      label={`${label} Remote Control progress`}
      class="md:border-l md:border-border md:pl-6"
    />
  {/if}
</li>
