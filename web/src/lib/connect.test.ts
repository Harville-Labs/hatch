import { expect, test } from "vitest";
import { harnesses, segments } from "./connect.ts";

test("backticks in a step mark code", () => {
	expect(segments("run `claude` in `~/project`.")).toEqual([
		{ text: "run ", code: false },
		{ text: "claude", code: true },
		{ text: " in ", code: false },
		{ text: "~/project", code: true },
		{ text: ".", code: false },
	]);
});

test("every harness step names the workspace's Host alias or its home folder", () => {
	for (const harness of harnesses("dev")) {
		expect(harness.steps.some((step) => step.includes("`dev`") || step.includes("`ssh dev`"))).toBe(
			true,
		);
		expect(harness.steps.length).toBeLessThanOrEqual(3);
	}
});
