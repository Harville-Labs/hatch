<script lang="ts">
import * as Alert from "@sivir-ui/svelte/components/alert";
import { Checkbox } from "@sivir-ui/svelte/components/checkbox";
import { codexRemoteControlSteps } from "../connect.ts";
import { harnessLabel, remoteControlHint, remoteControlNotice } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import RemoteControlConfirm from "./RemoteControlConfirm.svelte";
import SignInSteps from "./SignInSteps.svelte";
import StepList from "./StepList.svelte";

let {
	id,
	choices,
	checked = $bindable({}),
	logins,
	alias,
	class: className = "",
}: {
	id: string;
	choices: string[];
	checked?: Record<string, boolean>;
	logins: Logins;
	alias: string;
	class?: string;
} = $props();

let confirming = $state<string | null>(null);
const notice = $derived(
	confirming === null ? null : remoteControlNotice(confirming, alias, logins.flow(confirming) !== undefined),
);

function toggle(harness: string, on: boolean) {
	if (on) confirming = harness;
	else checked[harness] = false;
}

function confirm() {
	if (confirming !== null) checked[confirming] = true;
	confirming = null;
}
</script>

<fieldset class="min-w-0 {className}" aria-describedby={`${id}-hint`}>
	<legend class="[font-size:var(--font-size-label)] [font-weight:var(--font-weight-label)] leading-none">
		Remote Control
	</legend>
	<p id={`${id}-hint`} class="mt-1.5 text-xs text-foreground-muted">{remoteControlHint(choices)}</p>
	<div class="mt-3 flex flex-col gap-4">
		{#each choices as harness (harness)}
			{@const loginFlow = harness === "claude" ? logins.flow(harness) : undefined}
			{@const loginController = logins.controller(harness)}
			<div class="flex flex-col gap-3">
				<Checkbox
					bind:checked={() => checked[harness] ?? false, (on) => toggle(harness, on)}
					label={harnessLabel(harness)}
				/>
				{#if checked[harness] && loginFlow && loginController && loginFlow.login.state !== "loggedIn"}
					<div class="ml-6 flex flex-col gap-3 rounded-lg border border-border bg-background px-4 py-3.5">
						<Alert.Root variant="warning">
							<Alert.Description class="text-sm text-foreground">
								Claude isn't signed in, so its Remote Control can't connect yet. Sign in here or under
								<a href="#logins" class="font-medium underline underline-offset-2">Logins</a>. You can save
								the workspace either way.
							</Alert.Description>
						</Alert.Root>
						<SignInSteps id={`${id}-login-claude`} flow={loginFlow} controller={loginController} />
					</div>
				{:else if checked[harness] && harness === "codex"}
					<div class="ml-6 rounded-lg border border-border bg-background px-4 py-3.5">
						<p class="mb-2 text-sm">Codex needs its own login on the workspace:</p>
						<StepList steps={codexRemoteControlSteps(alias)} />
					</div>
				{/if}
			</div>
		{/each}
	</div>
</fieldset>

<RemoteControlConfirm {notice} onConfirm={confirm} onCancel={() => (confirming = null)} />
