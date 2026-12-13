import { describe, expect, test } from "vitest";
import type { Workspace } from "./api.ts";
import { editForm, restartFinished, restartsPod, updateBody } from "./edit.ts";

const workspace: Workspace = {
	name: "dev",
	state: "running",
	image: "ghcr.io/harville-labs/hatch/workspace:v1",
	size: "small",
	requests: { cpu: "500m", memory: "2Gi" },
	limits: { cpu: "1", memory: "2Gi" },
	disk: "10Gi",
	docker: false,
	desktop: false,
	requested: false,
	ssh: "ssh dev",
	remoteControl: ["claude"],
};

const both = ["claude", "codex"];

describe("edit body", () => {
	test("an untouched form changes nothing", () => {
		const body = updateBody(workspace, editForm(workspace), both);
		expect(body).toEqual({});
		expect(restartsPod(body)).toBe(false);
	});

	test("only the fields that changed are sent", () => {
		const form = {
			...editForm(workspace),
			image: " ghcr.io/harville-labs/hatch/workspace:v2 ",
			size: "small",
		};
		expect(updateBody(workspace, form, both)).toEqual({
			image: "ghcr.io/harville-labs/hatch/workspace:v2",
		});
	});

	test("a ttl is sent as typed, and 0 removes the expiry", () => {
		expect(updateBody(workspace, { ...editForm(workspace), ttl: "0" }, both)).toEqual({ ttl: "0" });
		expect(restartsPod({ ttl: "8h" })).toBe(false);
	});

	test("unticking every harness turns remote control off with an empty list", () => {
		const form = { ...editForm(workspace), remoteControl: { claude: false } };
		expect(updateBody(workspace, form, both)).toEqual({ remoteControl: [] });
	});

	test("adding a harness sends the whole new list and restarts the pod", () => {
		const form = { ...editForm(workspace), remoteControl: { claude: true, codex: true } };
		const body = updateBody(workspace, form, both);
		expect(body).toEqual({ remoteControl: ["claude", "codex"] });
		expect(restartsPod(body)).toBe(true);
	});

	test("a server that offers no remote control never gets the field", () => {
		const form = { ...editForm(workspace), remoteControl: {} };
		expect(updateBody(workspace, form, [])).toEqual({});
	});

	test("a harness the server no longer offers is kept", () => {
		const form = {
			...editForm({ ...workspace, remoteControl: ["codex", "claude"] }),
			remoteControl: { claude: false, codex: true },
		};
		expect(
			updateBody({ ...workspace, remoteControl: ["codex", "claude"] }, form, ["claude"]),
		).toEqual({
			remoteControl: ["codex"],
		});
	});
});

describe("restart", () => {
	const v2 = "ghcr.io/harville-labs/hatch/workspace:v2";
	test("a restart finishes only once the workspace runs the saved image", () => {
		const restart = { image: v2, done: false };
		expect(restartFinished(restart, { ...workspace, state: "starting", image: v2 }).done).toBe(
			false,
		);
		expect(restartFinished(restart, { ...workspace, state: "running" }).done).toBe(false);
		expect(restartFinished(restart, { ...workspace, state: "running", image: v2 }).done).toBe(true);
	});
	test("a finished restart stays finished", () => {
		expect(
			restartFinished({ image: v2, done: true }, { ...workspace, state: "starting" }).done,
		).toBe(true);
	});
});
