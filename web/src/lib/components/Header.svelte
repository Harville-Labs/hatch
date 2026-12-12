<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";

let { user, onSignOut, signingOut }: { user: string; onSignOut: () => void; signingOut: boolean } =
	$props();
</script>

<header class="border-b border-border">
	<div class="mx-auto flex h-12 max-w-5xl items-center justify-between gap-4 px-4 sm:px-6">
		<div class="flex items-center gap-2">
			<img src="/favicon.svg" alt="" class="size-5" />
			<span class="text-lg font-semibold tracking-tight">hatch</span>
		</div>
		<div class="flex min-w-0 items-center gap-3">
			<span class="truncate font-mono text-xs text-foreground-muted" title={user}>{user}</span>
			<Button variant="ghost" size="sm" loading={signingOut} onclick={onSignOut}>Sign out</Button>
		</div>
	</div>
</header>
