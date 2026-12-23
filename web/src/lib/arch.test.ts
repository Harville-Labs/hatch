import { expect, test } from "vitest";
import { anyArch, archChoices, describeArch } from "./arch.ts";

test("the arch selector is hidden while the cluster has nodes of one architecture or none", () => {
  expect(archChoices(undefined)).toEqual([]);
  expect(archChoices([])).toEqual([]);
  expect(archChoices(["amd64"])).toEqual([]);
});

test("with nodes of both architectures the selector offers any node first, then each one", () => {
  expect(archChoices(["amd64", "arm64"])).toEqual([anyArch, "amd64", "arm64"]);
  expect(describeArch(anyArch)).toBe("Any node");
  expect(describeArch("arm64")).toBe("arm64");
});
