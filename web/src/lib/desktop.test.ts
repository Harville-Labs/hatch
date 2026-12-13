import { describe, expect, test } from "vitest";
import { desktopStreamUrl } from "./desktop.ts";

describe("desktop stream url", () => {
	test("an https page streams over wss to its own host", () => {
		expect(desktopStreamUrl({ protocol: "https:", host: "hatch.example.com" }, "dev")).toBe(
			"wss://hatch.example.com/api/workspaces/dev/desktop",
		);
	});

	test("an http page streams over ws, with the name escaped", () => {
		expect(desktopStreamUrl({ protocol: "http:", host: "127.0.0.1:5173" }, "a/b")).toBe(
			"ws://127.0.0.1:5173/api/workspaces/a%2Fb/desktop",
		);
	});
});
