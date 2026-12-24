<script lang="ts">
import ArrowUpRight from "@lucide/svelte/icons/arrow-up-right";
import { Button } from "@sivir-ui/svelte/components/button";
import { CopyButton } from "@sivir-ui/svelte/components/copy-button";
import type { SignIn } from "../api.ts";
import { harnessLabel, signInUrl } from "../harnesses.ts";
import type { WorkspaceSignIns } from "../signins.svelte.ts";
import TextField from "./TextField.svelte";

let { name, signIn, signIns }: { name: string; signIn: SignIn; signIns: WorkspaceSignIns } =
  $props();

let code = $state("");

const label = $derived(harnessLabel(signIn.harness));
const pending = $derived(signIn.login?.state === "pending" ? signIn.login : undefined);
const url = $derived(signInUrl(pending?.url));
const busy = $derived(signIns.busy[signIn.harness]);

function send() {
  const sent = code.trim();
  code = "";
  if (sent !== "") signIns.sendCode(signIn.harness, sent);
}
</script>

{#if pending}
  <ol
    class="flex list-decimal flex-col gap-3 pl-4 text-sm text-foreground-muted marker:text-foreground-muted"
  >
    <li>
      {#if url}
        <span>Open the {label} sign-in page{pending.userCode ? " and enter this code" : ""}.</span>
        <div class="mt-1.5 flex flex-wrap items-center gap-2">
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
          <CopyButton text={url} label="Copy the link" variant="outline" size="sm">
            Copy link
          </CopyButton>
        </div>
      {:else}
        <span>Waiting for {label} to print its sign-in link.</span>
      {/if}
    </li>
    {#if pending.userCode}
      <li>
        <span>Enter the code, then approve the sign-in. This page updates by itself.</span>
        <div class="mt-1.5 flex items-center gap-2">
          <code
            class="rounded-sm bg-secondary px-2 py-1 font-mono text-base tracking-widest text-foreground"
          >
            {pending.userCode}
          </code>
          <CopyButton text={pending.userCode} label="Copy the code" />
        </div>
      </li>
    {:else}
      <li>
        <fieldset
          aria-label={`${label} sign-in code`}
          class="m-0 flex min-w-0 flex-col gap-2 border-0 p-0 sm:flex-row sm:items-end"
        >
          <div class="min-w-0 flex-1">
            <TextField
              id={`${name}-${signIn.harness}-code`}
              type="password"
              bind:value={code}
              placeholder="Paste the code"
              onkeydown={(event: KeyboardEvent) => {
                if (event.key !== "Enter") return;
                event.preventDefault();
                send();
              }}
            >
              {#snippet label()}Code from the sign-in page{/snippet}
            </TextField>
          </div>
          <Button
            type="button"
            class="self-start sm:self-auto"
            onclick={send}
            disabled={code.trim() === ""}
            loading={busy === "code"}
            loadingLabel="Checking"
          >
            Send code
          </Button>
        </fieldset>
      </li>
    {/if}
  </ol>
  <div class="flex flex-wrap items-center gap-2 text-xs text-foreground-muted">
    <span>Code expired, or nothing happened?</span>
    <Button
      variant="ghost"
      size="sm"
      loading={busy === "start"}
      loadingLabel="Starting"
      onclick={() => signIns.signIn(signIn.harness)}
    >
      Start over
    </Button>
  </div>
{/if}
