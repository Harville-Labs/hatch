<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount } from "svelte";
import { type AppRequest, decideAppRequest, getAppRequest } from "#lib/api.ts";
import { useApp } from "#lib/app.svelte.ts";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import TextField from "#lib/components/TextField.svelte";
import { describeScope } from "#lib/tokens.ts";
import { page } from "$app/state";

const app = useApp();

type View =
  | { kind: "enter" }
  | { kind: "loading" }
  | { kind: "asked"; request: AppRequest }
  | { kind: "decided"; name: string; approved: boolean };

let view = $state<View>({ kind: "enter" });
let code = $state("");
let pending = $state<"approve" | "refuse" | null>(null);
let error = $state("");

onMount(() => {
  code = page.url.searchParams.get("code") ?? "";
  if (code !== "") find();
});

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

async function find() {
  error = "";
  view = { kind: "loading" };
  try {
    view = { kind: "asked", request: await getAppRequest(code.trim()) };
  } catch (err) {
    error = message(err);
    view = { kind: "enter" };
  }
}

function submit(event: SubmitEvent) {
  event.preventDefault();
  if (code.trim() !== "") find();
}

async function decide(request: AppRequest, approve: boolean) {
  error = "";
  pending = approve ? "approve" : "refuse";
  try {
    await decideAppRequest(request.code, approve);
    view = { kind: "decided", name: request.app, approved: approve };
  } catch (err) {
    error = message(err);
  } finally {
    pending = null;
  }
}
</script>

<svelte:head><title>Connect an app · hatch</title></svelte:head>

<main id="main" class="mx-auto max-w-lg px-4 pt-12 pb-16 sm:px-6">
  <div aria-live="polite">
    <Card.Root class="gap-0 p-7">
      {#if view.kind === "loading"}
        <Skeleton class="h-40 w-full" />
        <span class="sr-only">Looking up the app</span>
      {:else if view.kind === "enter"}
        <h1 class="text-xl font-semibold tracking-tight">Connect an app</h1>
        <form onsubmit={submit} class="mt-5 flex flex-col gap-5">
          <TextField
            id="connect-code"
            bind:value={code}
            autocomplete="off"
            autocapitalize="characters"
            placeholder="BCDF-GHJK"
          >
            {#snippet label()}Code{/snippet}
            {#snippet hint()}The app shows this code when you connect it to hatch.{/snippet}
          </TextField>
          {#if error}<ErrorNotice message={error} />{/if}
          <Button type="submit" class="self-end" disabled={code.trim() === ""}>Continue</Button>
        </form>
      {:else if view.kind === "asked"}
        {@const request = view.request}
        <h1 class="text-xl font-semibold tracking-tight">Connect {request.app} to hatch?</h1>
        <p class="mt-2 text-sm text-foreground-muted">
          Check that {request.app} shows this code. If you didn't just start this yourself, refuse
          it.
        </p>
        <p class="mt-4 text-center font-mono text-2xl font-semibold tracking-widest">
          {request.code}
        </p>
        <p class="mt-5 text-sm">
          As <span class="font-mono">{app.session.user}</span>, for 90 days or until you disconnect
          it, it can:
        </p>
        <ul class="mt-2 flex list-disc flex-col gap-1.5 pl-5 text-sm">
          {#each request.scopes as scope (scope)}
            <li>{describeScope(scope)}</li>
          {/each}
        </ul>
        <p class="mt-4 text-xs text-foreground-muted">
          The app chose its own name, and hatch can't check it.
        </p>
        {#if error}<ErrorNotice class="mt-4" message={error} />{/if}
        <div class="mt-6 flex justify-end gap-2">
          <Button
            variant="ghost"
            disabled={pending !== null}
            loading={pending === "refuse"}
            loadingLabel="Refusing"
            onclick={() => decide(request, false)}
          >
            Refuse
          </Button>
          <Button
            disabled={pending !== null}
            loading={pending === "approve"}
            loadingLabel="Connecting"
            onclick={() => decide(request, true)}
          >
            Connect
          </Button>
        </div>
      {:else}
        <h1 class="text-xl font-semibold tracking-tight">
          {view.approved ? `${view.name} is connected` : `You refused ${view.name}`}
        </h1>
        <p class="mt-2 text-sm text-foreground-muted">
          {view.approved
            ? "Go back to the app. You can disconnect it on your Account page."
            : "It can't reach hatch. You can close this page."}
        </p>
        {#if view.approved}
          <Button href="/account#tokens" variant="ghost" class="mt-5 self-start">
            Open Account
          </Button>
        {/if}
      {/if}
    </Card.Root>
  </div>
</main>
