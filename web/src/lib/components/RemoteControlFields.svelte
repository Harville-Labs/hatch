<script lang="ts">
import * as RadioGroup from "@sivir-ui/svelte/components/radio-group";
import { harnessLabel, harnessWhere, signInNote } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import SignInSteps from "./SignInSteps.svelte";

let {
  id,
  choices,
  value = $bindable(""),
  current = [],
  off = false,
  logins,
  class: className = "",
}: {
  id: string;
  choices: string[];
  value?: string | null;
  current?: string[];
  off?: boolean;
  logins: Logins;
  class?: string;
} = $props();

const several = $derived(current.length > 1 && value === null);
</script>

<fieldset class="min-w-0 {className}" aria-describedby={`${id}-hint`}>
  <legend
    class="[font-size:var(--font-size-label)] [font-weight:var(--font-weight-label)] leading-none"
  >
    Remote Control
  </legend>
  <p id={`${id}-hint`} class="mt-1.5 text-xs text-foreground-muted">
    Pick the app you'll drive it from. The workspace still sleeps once nobody drives it for its idle
    timeout. Wake it here and Remote Control connects again.
  </p>
  {#if several}
    <p class="mt-2 text-xs text-foreground" role="note">
      It runs {current.map(harnessLabel).join(" and ")} today. Picking one replaces them.
    </p>
  {/if}
  <RadioGroup.Root
    name={id}
    bind:value={() => value ?? undefined, (next) => (value = next ?? "")}
    class="mt-3 gap-0 divide-y divide-border rounded-lg border border-border bg-card"
  >
    {#each choices as harness (harness)}
      {@const shared = logins.flow(harness)}
      {@const controller = logins.controller(harness)}
      <div class="flex flex-col gap-3 px-4 py-3">
        <RadioGroup.Item
          id={`${id}-${harness}`}
          value={harness}
          label={harnessLabel(harness)}
          description={`From ${harnessWhere(harness)}. ${signInNote(harness, shared?.login.state)}`}
        />
        {#if value === harness && shared && controller && shared.login.state !== "loggedIn"}
          <div class="ml-6 flex flex-col gap-3 rounded-md bg-background px-3.5 py-3">
            <p class="text-sm">
              Link {harnessLabel(harness)} now, or later from your
              <a href="/account" class="font-medium underline underline-offset-2">Account</a>. You
              can create the workspace either way.
            </p>
            <SignInSteps id={`${id}-login-${harness}`} flow={shared} {controller} />
          </div>
        {/if}
      </div>
    {/each}
    {#if off}
      <div class="px-4 py-3">
        <RadioGroup.Item
          id={`${id}-off`}
          value=""
          label="Off"
          description="SSH only. hatch may put it to sleep when it's idle."
        />
      </div>
    {/if}
  </RadioGroup.Root>
</fieldset>
