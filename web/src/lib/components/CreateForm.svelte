<script lang="ts">
import { Button } from "@sivir-ui/svelte/components/button";
import * as Card from "@sivir-ui/svelte/components/card";
import { Checkbox } from "@sivir-ui/svelte/components/checkbox";
import { untrack } from "svelte";
import { createWorkspace, type Session, type Workspace } from "../api.ts";
import { imageSuggestion, needsTag } from "../format.ts";
import { remoteControlChoices, remoteControlField } from "../harnesses.ts";
import type { Logins } from "../logins.svelte.ts";
import ErrorNotice from "./ErrorNotice.svelte";
import RemoteControlFields from "./RemoteControlFields.svelte";
import SizeSelect from "./SizeSelect.svelte";
import TextField from "./TextField.svelte";

let {
	options,
	logins,
	onCreated,
	onCancel,
}: {
	options: Session["options"];
	logins: Logins;
	onCreated: (workspace: Workspace) => void;
	onCancel?: () => void;
} = $props();

const suggestions = $derived(options.images.map(imageSuggestion));

let name = $state("");
let image = $state(untrack(() => imageSuggestion(options.images[0] ?? "")));
let size = $state(untrack(() => options.defaultSize));
let disk = $state(untrack(() => options.disk));
let ttl = $state("");
let docker = $state(false);
let desktop = $state(false);
let remoteControl = $state<Record<string, boolean>>({});
let pending = $state(false);
let error = $state("");

const remoteChoices = $derived(remoteControlChoices(options.remoteControl));

const imageNeedsTag = $derived(image.endsWith(":") || (image !== "" && needsTag(image)));

async function submit(event: SubmitEvent) {
	event.preventDefault();
	pending = true;
	error = "";
	try {
		const created = await createWorkspace({
			name: name.trim(),
			image: image.trim(),
			size,
			disk: disk.trim() || undefined,
			ttl: ttl.trim() || undefined,
			docker,
			desktop,
			remoteControl: remoteControlField(remoteChoices, remoteControl),
		});
		name = "";
		ttl = "";
		onCreated(created);
	} catch (err) {
		error = err instanceof Error ? err.message : String(err);
	} finally {
		pending = false;
	}
}
</script>

<Card.Root class="gap-0 p-0">
	<form onsubmit={submit} aria-labelledby="create-heading" novalidate>
		<div class="border-b border-border px-5 py-4">
			<h2 id="create-heading" class="text-lg font-semibold tracking-tight">New workspace</h2>
			<p class="mt-0.5 text-sm text-foreground-muted">
				A workspace keeps its home folder when it sleeps. Disk, Docker and desktop can't change later.
			</p>
		</div>

		<div class="grid gap-x-4 gap-y-5 px-5 py-5 sm:grid-cols-2">
			<TextField id="ws-name" bind:value={name} required maxlength={63} placeholder="dev">
				{#snippet label()}Name{/snippet}
				{#snippet hint()}Lowercase letters, digits and dashes. Also your SSH user.{/snippet}
			</TextField>

			<SizeSelect id="ws-size" sizes={options.sizes} bind:value={size} />

			<div class="sm:col-span-2">
				<TextField id="ws-image" bind:value={image} list="ws-images" required>
					{#snippet label()}Image{/snippet}
					{#snippet hint()}
						{#if imageNeedsTag}
							Type a tag or digest after the repository, such as <code class="font-mono text-foreground"
								>:v1.2.0</code
							>.
						{:else}
							One of the images your administrator allows.
						{/if}
					{/snippet}
				</TextField>
				<datalist id="ws-images">
					{#each suggestions as suggestion (suggestion)}
						<option value={suggestion}></option>
					{/each}
				</datalist>
			</div>

			<TextField id="ws-disk" bind:value={disk}>
				{#snippet label()}Disk{/snippet}
				{#snippet hint()}Size of the home volume, such as 20Gi.{/snippet}
			</TextField>

			<TextField id="ws-ttl" bind:value={ttl} placeholder="8h">
				{#snippet label()}Stop after <span class="font-normal text-foreground-muted">(optional)</span>{/snippet}
				{#snippet hint()}Leave empty to keep it until you delete it. Its home is kept.{/snippet}
			</TextField>

			<Checkbox
				bind:checked={docker}
				label="Docker"
				description="Runs a Docker daemon of its own beside the workspace."
			/>
			<Checkbox
				bind:checked={desktop}
				label="Desktop"
				description="Runs a display that GUI apps open on, for computer use."
			/>

			{#if remoteChoices.length > 0}
				<RemoteControlFields
					id="ws-remote"
					class="sm:col-span-2"
					choices={remoteChoices}
					bind:checked={remoteControl}
					{logins}
					alias={name.trim() || "<name>"}
				/>
			{/if}
		</div>

		<div aria-live="polite" class="px-5 empty:hidden">
			{#if error}
				<ErrorNotice class="mb-5" message={error} />
			{/if}
		</div>

		<div class="flex justify-end gap-2 border-t border-border px-5 py-3">
			{#if onCancel}
				<Button type="button" variant="ghost" onclick={onCancel}>Cancel</Button>
			{/if}
			<Button type="submit" loading={pending} loadingLabel="Creating">Create workspace</Button>
		</div>
	</form>
</Card.Root>
