import { describe, expect, test } from "vitest";
import { resultPreview } from "./tasks.ts";

describe("task results", () => {
  test("a short result is shown whole with its whitespace collapsed", () => {
    expect(resultPreview("Opened PR #42.\n\n  Tests pass.")).toBe("Opened PR #42. Tests pass.");
  });

  test("a long result is cut to the limit and ends with an ellipsis", () => {
    const preview = resultPreview("word ".repeat(100), 20);
    expect(preview.length).toBeLessThanOrEqual(20);
    expect(preview.endsWith("…")).toBe(true);
  });

  test("no result is an empty preview", () => {
    expect(resultPreview(undefined)).toBe("");
  });
});
