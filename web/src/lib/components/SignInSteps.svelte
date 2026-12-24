<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { harnessLabel, signInUrl } from "../harnesses.ts";
import type { LoginController, LoginFlow } from "../login.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import TextField from "./TextField.svelte";

let { id, flow, controller }: { id: string; flow: LoginFlow; controller: LoginController } =
  $props();

let code = $state("");

const harness = $derived(harnessLabel(flow.login.harness));
const loginState = $derived(flow.login.state);
const url = $derived(signInUrl(flow.login.url));

async function send() {
  const sent = code.trim();
  code = "";
  if (sent === "") return;
  await controller.sendCode(sent);
}

function sendOnEnter(event: KeyboardEvent) {
  if (event.key !== "Enter") return;
  event.preventDefault();
  send();
}
</script>

<div class="flex flex-col gap-3">
  {#if loginState === "pending"}
    <ol
      class="flex list-decimal flex-col gap-3 pl-4 text-sm text-foreground-muted marker:text-foreground-muted"
    >
      <li>
        {#if url}
          <span>Open the {harness} sign-in page and approve the login.</span>
          <div class="mt-1.5">
            <Button
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              variant="outline"
              size="sm"
              class="gap-1"
            >
              Open sign-in page<ArrowUpRight class="size-3.5" aria-hidden="true" />
            </Button>
          </div>
        {:else}
          <span>Get a new sign-in link for {harness}.</span>
          <div class="mt-1.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={flow.busy === "start"}
              loadingLabel="Starting"
              onclick={() => controller.start()}
            >
              Get the link
            </Button>
          </div>
        {/if}
      </li>
      <li>
        <fieldset
          aria-label={`${harness} sign-in code`}
          class="m-0 flex min-w-0 flex-col gap-2 border-0 p-0 sm:flex-row sm:items-end"
        >
          <div class="min-w-0 flex-1">
            <TextField
              id={`${id}-code`}
              type="password"
              bind:value={code}
              placeholder="Paste the code"
              onkeydown={sendOnEnter}
            >
              {#snippet label()}Code from the sign-in page{/snippet}
            </TextField>
          </div>
          <Button
            type="button"
            class="self-start sm:self-auto"
            onclick={send}
            disabled={code.trim() === ""}
            loading={flow.busy === "code"}
            loadingLabel="Checking"
          >
            Send code
          </Button>
        </fieldset>
      </li>
    </ol>
  {:else if loginState === "none" || loginState === "failed"}
    <div class="flex flex-wrap items-center gap-3">
      <Button
        type="button"
        variant="outline"
        size="sm"
        loading={flow.busy === "start"}
        loadingLabel="Starting"
        onclick={() => controller.start()}
      >
        {loginState === "failed" ? `Link ${harness} again` : `Link ${harness}`}
      </Button>
      {#if loginState === "failed"}
        <span class="text-xs text-foreground-muted">The last link didn't finish.</span>
      {/if}
    </div>
  {/if}

  <div aria-live="polite" class="empty:hidden">
    {#if flow.error}
      <ErrorNotice message={flow.error} />
    {/if}
  </div>
</div>
