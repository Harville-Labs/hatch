<script lang="ts">
import { Badge } from "@sivir-ui/svelte/components/badge";
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { describeUpdated } from "../format.ts";
import { harnessLabel, loginStatus } from "../harnesses.ts";
import type { LoginFlow } from "../login.ts";
import type { Logins } from "../logins.svelte.ts";
import ConfirmDialog, { type Confirmation } from "./ConfirmDialog.svelte";
import SignInSteps from "./SignInSteps.svelte";
import { toneVariant } from "./StateBadge.svelte";

let { logins, now }: { logins: Logins; now: Date } = $props();

let confirmation = $state<Confirmation | null>(null);

function confirmSignOut(flow: LoginFlow) {
	const controller = logins.controller(flow.login.harness);
	if (!controller) return;
	const label = harnessLabel(flow.login.harness);
	confirmation = {
		title: `Sign out of ${label}?`,
		description: `All your workspaces lose this ${label} login, and Remote Control for it stops. You can sign in again here.`,
		action: "Sign out",
		pendingLabel: "Signing out",
		run: async () => {
			await controller.end();
			const error = logins.flow(flow.login.harness)?.error;
			if (error) throw new Error(error);
		},
	};
}
</script>

{#if logins.flows}
	<section id="logins" aria-labelledby="logins-heading" class="mt-12 scroll-mt-6">
		<h2 id="logins-heading" class="text-lg font-semibold tracking-tight">Logins</h2>
		<p class="mt-0.5 max-w-3xl text-sm text-foreground-muted">
			One sign-in is shared by all your workspaces, running ones included, within about 30 seconds. hatch
			never shows the code or the tokens back.
		</p>

		<Card.Root class="mt-4 gap-0 overflow-hidden p-0">
			{#if logins.flows.length === 0}
				<p class="px-5 py-5 text-sm text-foreground-muted">No agent offers a shared login yet.</p>
			{:else}
				<ul class="divide-y divide-border">
					{#each logins.flows as flow (flow.login.harness)}
						{@const status = loginStatus[flow.login.state]}
						{@const controller = logins.controller(flow.login.harness)}
						<li class="flex flex-col gap-3 px-5 py-3.5">
							<div class="flex items-center gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex min-w-0 items-center gap-2">
										<h3 class="truncate text-base font-medium">{harnessLabel(flow.login.harness)}</h3>
										<Badge
											variant={toneVariant[status.tone]}
											dot
											class="h-5 px-1.5 py-0 font-mono text-[11px] [&_[data-badge-dot]]:opacity-100 {flow.polling
												? '[&_[data-badge-dot]]:animate-pulse'
												: ''}"
										>
											{status.label}
										</Badge>
									</div>
									<p class="mt-0.5 text-xs text-foreground-muted">
										{describeUpdated(flow.login.updatedAt, now)}
									</p>
								</div>
								{#if flow.login.state === "loggedIn"}
									<Button variant="outline" size="sm" onclick={() => confirmSignOut(flow)}>Sign out</Button>
								{/if}
							</div>
							{#if controller && flow.login.state !== "loggedIn"}
								<SignInSteps id={`login-${flow.login.harness}`} {flow} {controller} />
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</Card.Root>
	</section>

	<ConfirmDialog {confirmation} onClose={() => (confirmation = null)} />
{/if}
