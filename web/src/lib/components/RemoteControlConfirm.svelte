<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Modal from "@sivir-ui/svelte/components/modal";
import type { RemoteControlNotice } from "../harnesses.ts";
import StepList from "./StepList.svelte";

let {
	notice,
	onConfirm,
	onCancel,
}: { notice: RemoteControlNotice | null; onConfirm: () => void; onCancel: () => void } = $props();

let shown = $state<RemoteControlNotice | null>(null);

$effect(() => {
	if (notice !== null) shown = notice;
});

function openChange(open: boolean) {
	if (!open) onCancel();
}
</script>

<Modal.Root open={notice !== null} onOpenChange={openChange} orientation="vertical">
	<Modal.Content role="alertdialog" size="md">
		<div class="flex flex-col gap-4">
			<Modal.Header>
				<Modal.Title>{shown?.title}</Modal.Title>
				<Modal.Description class="wrap-anywhere">{shown?.awake}</Modal.Description>
			</Modal.Header>
			{#if shown && shown.next.length > 0}
				<div class="flex flex-col gap-2">
					<p class="text-sm font-medium">Then, in the workspace</p>
					<StepList steps={shown.next} />
				</div>
			{/if}
			<p class="text-sm text-foreground-muted">{shown?.login}</p>
			<div class="flex justify-end gap-2">
				<Button type="button" variant="ghost" onclick={onCancel}>Cancel</Button>
				<Button type="button" onclick={onConfirm}>Turn on</Button>
			</div>
		</div>
	</Modal.Content>
</Modal.Root>
