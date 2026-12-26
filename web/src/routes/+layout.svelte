<script lang="ts">
import "../app.css";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Skeleton } from "@sivir-ui/svelte/components/skeleton";
import { onMount, type Snippet } from "svelte";
import { getSession, signOut } from "#lib/api.ts";
import { App, provideApp } from "#lib/app.svelte.ts";
import AppHeader from "#lib/components/AppHeader.svelte";
import ErrorNotice from "#lib/components/ErrorNotice.svelte";
import SignedOut from "#lib/components/SignedOut.svelte";
import { type SignInProblem, signInProblem } from "#lib/format.ts";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

let { children }: { children: Snippet } = $props();

type View =
  | { kind: "loading" }
  | { kind: "signedOut"; problem: SignInProblem | null }
  | { kind: "failed"; message: string }
  | { kind: "ready" };

const holder = $state<{ app: App | null }>({ app: null });
provideApp(holder);

let view = $state<View>({ kind: "loading" });
let signingOut = $state(false);
let signOutError = $state("");

$effect(() => {
  const scheme = window.matchMedia("(prefers-color-scheme: dark)");
  const apply = () => document.documentElement.classList.toggle("dark", scheme.matches);
  apply();
  scheme.addEventListener("change", apply);
  return () => scheme.removeEventListener("change", apply);
});

onMount(() => {
  const problem = signInProblem(page.url.searchParams);
  if (problem) replaceState(page.url.pathname, {});
  let app: App | null = null;
  const ticker = setInterval(() => {
    if (app) app.now = new Date();
  }, 30_000);
  getSession()
    .then((session) => {
      if (session === null) {
        view = { kind: "signedOut", problem };
        return;
      }
      app = new App(session);
      if (app.remoteControl) app.logins.load();
      holder.app = app;
      view = { kind: "ready" };
    })
    .catch((err) => {
      view = { kind: "failed", message: err instanceof Error ? err.message : String(err) };
    });
  return () => {
    clearInterval(ticker);
    app?.logins.dispose();
  };
});

async function handleSignOut() {
  signingOut = true;
  signOutError = "";
  try {
    await signOut();
    holder.app?.logins.dispose();
    holder.app = null;
    view = { kind: "signedOut", problem: null };
  } catch (err) {
    signOutError = `Couldn't sign out: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    signingOut = false;
  }
}
</script>

{#if view.kind === "loading"}
  <div aria-busy="true">
    <div class="h-12 border-b border-border"></div>
    <div class="mx-auto max-w-5xl px-4 py-8 sm:px-6">
      <Skeleton class="h-6 w-36" />
      <Skeleton class="mt-6 h-40 w-full" />
    </div>
    <span class="sr-only">Loading hatch</span>
  </div>
{:else if view.kind === "signedOut"}
  <SignedOut
    problem={view.problem}
    returnTo={page.url.pathname === "/connect" ? page.url.pathname + page.url.search : null}
  />
{:else if view.kind === "failed"}
  <main class="grid min-h-dvh place-items-center px-4">
    <Card.Root class="w-full max-w-md gap-0 p-7">
      <h1 class="text-xl font-semibold tracking-tight">hatch didn't answer</h1>
      <ErrorNotice class="mt-4" message={view.message} />
      <Button class="mt-6 self-start" onclick={() => window.location.reload()}>Try again</Button>
    </Card.Root>
  </main>
{:else if holder.app}
  <AppHeader
    user={holder.app.session.user}
    operator={holder.app.session.operator}
    onSignOut={handleSignOut}
    {signingOut}
  />
  {#if signOutError}
    <div class="mx-auto max-w-5xl px-4 pt-4 sm:px-6"><ErrorNotice message={signOutError} /></div>
  {/if}
  {@render children()}
{/if}
