import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { poll } from "./poll.ts";

function fakePage() {
  const listeners = new Set<() => void>();
  return {
    hidden: false,
    addEventListener: (_: "visibilitychange", l: () => void) => listeners.add(l),
    removeEventListener: (_: "visibilitychange", l: () => void) => listeners.delete(l),
    show() {
      this.hidden = false;
      for (const l of listeners) l();
    },
    listeners,
  };
}

describe("live refresh", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  test("refreshes on each interval while the page is visible", () => {
    const refresh = vi.fn();
    poll(refresh, 1000, fakePage());
    vi.advanceTimersByTime(3000);
    expect(refresh).toHaveBeenCalledTimes(3);
  });

  test("skips refreshes while hidden and catches up the moment it is shown", () => {
    const refresh = vi.fn();
    const page = fakePage();
    page.hidden = true;
    poll(refresh, 1000, page);
    vi.advanceTimersByTime(5000);
    expect(refresh).not.toHaveBeenCalled();
    page.show();
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  test("stopping ends the timer and the listener", () => {
    const refresh = vi.fn();
    const page = fakePage();
    const stop = poll(refresh, 1000, page);
    stop();
    vi.advanceTimersByTime(5000);
    page.show();
    expect(refresh).not.toHaveBeenCalled();
    expect(page.listeners.size).toBe(0);
  });
});
