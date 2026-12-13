import type { UpdateInput, Workspace } from "./api.ts";

export type EditForm = {
	image: string;
	size: string;
	ttl: string;
	remoteControl: Record<string, boolean>;
};

export function editForm(workspace: Workspace): EditForm {
	return {
		image: workspace.image,
		size: workspace.size ?? "",
		ttl: "",
		remoteControl: Object.fromEntries((workspace.remoteControl ?? []).map((name) => [name, true])),
	};
}

function sameSet(a: string[], b: string[]): boolean {
	return a.length === b.length && a.every((name) => b.includes(name));
}

export function updateBody(workspace: Workspace, form: EditForm, choices: string[]): UpdateInput {
	const body: UpdateInput = {};
	const image = form.image.trim();
	if (image !== "" && image !== workspace.image) body.image = image;
	if (form.size !== "" && form.size !== workspace.size) body.size = form.size;
	const ttl = form.ttl.trim();
	if (ttl !== "") body.ttl = ttl;
	if (choices.length > 0) {
		const current = workspace.remoteControl ?? [];
		const kept = current.filter((name) => !choices.includes(name));
		const chosen = [...kept, ...choices.filter((name) => form.remoteControl[name])];
		if (!sameSet(chosen, current)) body.remoteControl = chosen;
	}
	return body;
}

export function restartsPod(body: UpdateInput): boolean {
	return body.image !== undefined || body.size !== undefined || body.remoteControl !== undefined;
}

export type Restart = { image: string; done: boolean };

export function restartFinished(restart: Restart, workspace: Workspace): Restart {
	return {
		...restart,
		done: restart.done || (workspace.state === "running" && workspace.image === restart.image),
	};
}
