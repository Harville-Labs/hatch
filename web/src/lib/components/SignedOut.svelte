<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import type { SignInProblem } from "../format.ts";
import ErrorNotice from "./ErrorNotice.svelte";

let { problem, returnTo }: { problem: SignInProblem | null; returnTo: string | null } = $props();

const signIn = $derived(
  returnTo === null ? "/auth/login" : `/auth/login?${new URLSearchParams({ return: returnTo })}`,
);

const messages: Record<SignInProblem, string> = {
  failed:
    "Sign-in didn't finish. Try again; if it keeps failing, ask your administrator to check the hatch-api logs.",
  unmapped:
    "No hatch User maps your account; ask your administrator to set spec.oidc on your User.",
};
</script>

<main class="grid min-h-dvh place-items-center px-4">
  <Card.Root class="w-full max-w-sm gap-0 p-7">
    <img src="/favicon.svg" alt="" class="size-7" />
    <h1 class="mt-5 text-xl font-semibold tracking-tight">Sign in to hatch</h1>
    <p class="mt-1 text-sm text-foreground-muted">
      Create workspaces, wake them, and get the SSH settings your agent needs.
    </p>
    {#if problem}
      <ErrorNotice class="mt-5" message={messages[problem]} />
    {/if}
    <Button href={signIn} data-sveltekit-reload class="mt-6 w-full">Sign in</Button>
  </Card.Root>
</main>
