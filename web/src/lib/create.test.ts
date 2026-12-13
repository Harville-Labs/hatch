import { expect, test } from "vitest";
import type { Session } from "./api.ts";
import { createBody, createFields } from "./create.ts";

const options: Session["options"] = {
	images: ["ghcr.io/harville-labs/hatch-workspace"],
	sizes: [],
	defaultSize: "medium",
	disk: "20Gi",
};

test("untouched options create a workspace hatch names, on its own image, with just Remote Control", () => {
	expect(JSON.parse(JSON.stringify(createBody(createFields(options), ["claude"])))).toEqual({
		size: "medium",
		disk: "20Gi",
		remoteControl: ["claude"],
	});
});

test("filled-in options are sent trimmed", () => {
	const body = createBody(
		{ ...createFields(options), name: " dev ", image: " img:v1 ", ttl: "8h", docker: true },
		undefined,
	);
	expect(body).toMatchObject({ name: "dev", image: "img:v1", ttl: "8h", docker: true });
	expect(body.remoteControl).toBeUndefined();
});
