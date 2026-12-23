import { describe, expect, test } from "vitest";
import { afterDrop, desktopStreamUrl } from "./desktop.ts";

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

describe("a dropped stream", () => {
  test("reopens after an idle drop, as a proxy's idle timeout makes", () => {
    expect(afterDrop(100_000, 0)).toEqual({ reconnect: true, quickDrops: 0 });
  });

  test("stops reopening after three drops in a row that never settled", () => {
    let drop = { reconnect: true, quickDrops: 0 };
    for (let i = 0; i < 3; i++) drop = afterDrop(2_000, drop.quickDrops);
    expect(drop.reconnect).toBe(true);
    expect(afterDrop(2_000, drop.quickDrops).reconnect).toBe(false);
  });

  test("stays closed when the API ends it at its hour", () => {
    expect(afterDrop(60 * 60_000, 0).reconnect).toBe(false);
  });
});
