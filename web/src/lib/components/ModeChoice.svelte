<script lang="ts" module>
export type Mode = "remote" | "ssh";
</script>

<script lang="ts">
import RadioTower from "@lucide/svelte/icons/radio-tower";
import Terminal from "@lucide/svelte/icons/terminal";

let { mode = $bindable() }: { mode: Mode } = $props();

const choices = [
  {
    value: "remote",
    icon: RadioTower,
    title: "Remote Control",
    text: "Drive it from Claude, Codex, T3 Code, OpenCode, Antigravity or Scuttle on any device. hatch runs the agent in the workspace.",
  },
  {
    value: "ssh",
    icon: Terminal,
    title: "SSH",
    text: "Connect from a terminal, an editor, or an agent on your computer.",
  },
] as const;
</script>

<fieldset class="grid gap-3 sm:grid-cols-2">
  <legend class="sr-only">How you'll use it</legend>
  {#each choices as choice (choice.value)}
    {@const Icon = choice.icon}
    <label
      class="flex cursor-pointer gap-3 rounded-lg bg-card px-4 py-3.5 shadow-[inset_0_0_0_1px_var(--color-border)] transition-[box-shadow,scale] duration-150 ease-out active:scale-[0.98] has-checked:shadow-[inset_0_0_0_2px_var(--color-primary)] has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-primary motion-reduce:transition-none"
    >
      <input type="radio" name="mode" value={choice.value} bind:group={mode} class="sr-only" />
      <Icon class="mt-0.5 size-5 shrink-0 text-foreground-muted" aria-hidden="true" />
      <span class="flex flex-col gap-0.5">
        <span class="text-sm font-medium">{choice.title}</span>
        <span class="text-sm text-foreground-muted">{choice.text}</span>
      </span>
    </label>
  {/each}
</fieldset>
