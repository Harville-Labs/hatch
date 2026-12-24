<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import { page } from "$app/state";

let {
  user,
  operator = false,
  onSignOut,
  signingOut,
}: { user: string; operator?: boolean; onSignOut: () => void; signingOut: boolean } = $props();

const links = $derived([
  {
    href: "/",
    label: "Workspaces",
    active: (path: string) => path !== "/account" && path !== "/admin",
  },
  { href: "/account", label: "Account", active: (path: string) => path === "/account" },
  ...(operator
    ? [{ href: "/admin", label: "Operator", active: (path: string) => path === "/admin" }]
    : []),
]);
</script>

<a
  href="#main"
  class="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-card focus:px-3 focus:py-2 focus:text-sm"
>
  Skip to content
</a>
<header class="border-b border-border">
  <div class="mx-auto flex h-12 max-w-5xl items-center justify-between gap-4 px-4 sm:px-6">
    <div class="flex min-w-0 items-center gap-3 sm:gap-6">
      <a href="/" class="flex shrink-0 items-center gap-2 rounded-sm">
        <img src="/favicon.svg" alt="" class="size-5" />
        <span class="sr-only text-lg font-semibold tracking-tight sm:not-sr-only">hatch</span>
      </a>
      <nav aria-label="Main" class="flex h-12 items-stretch gap-1">
        {#each links as link (link.href)}
          {@const active = link.active(page.url.pathname)}
          <a
            href={link.href}
            aria-current={active ? "page" : undefined}
            class="relative flex items-center px-1.5 text-sm sm:px-2 transition-colors duration-150 {active
              ? 'text-foreground'
              : 'text-foreground-muted hover:text-foreground'}"
          >
            {link.label}
            <span
              aria-hidden="true"
              class="absolute inset-x-2 bottom-0 h-0.5 origin-center rounded-full bg-foreground transition-[opacity,scale] duration-200 ease-out motion-reduce:transition-none {active
                ? 'scale-x-100 opacity-100'
                : 'scale-x-50 opacity-0'}"
            ></span>
          </a>
        {/each}
      </nav>
    </div>
    <div class="flex min-w-0 items-center gap-3">
      <span class="hidden truncate font-mono text-xs text-foreground-muted sm:inline" title={user}>
        {user}
      </span>
      <Button variant="ghost" size="sm" loading={signingOut} onclick={onSignOut}>Sign out</Button>
    </div>
  </div>
</header>
