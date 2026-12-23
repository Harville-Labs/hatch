import { describe, expect, test } from "vitest";
import type { QuotaReport, Workspace } from "./api.ts";
import {
  anyStarting,
  describeExpiry,
  describeImage,
  describeInUse,
  describeSince,
  describeSize,
  describeUpdated,
  formatBytes,
  formatCPU,
  imageSuggestion,
  needsTag,
  parseQuantity,
  quotaRows,
  signInProblem,
} from "./format.ts";

describe("quantities", () => {
  test("millicores, plain cores and exponents parse to cores", () => {
    expect(parseQuantity("1500m")).toBe(1.5);
    expect(parseQuantity("4")).toBe(4);
    expect(parseQuantity("1e3")).toBe(1000);
  });

  test("binary and decimal byte suffixes parse to bytes", () => {
    expect(parseQuantity("2Gi")).toBe(2 * 2 ** 30);
    expect(parseQuantity("10G")).toBe(10e9);
  });

  test("an unknown suffix is not a quantity", () => {
    expect(parseQuantity("2GB")).toBeUndefined();
    expect(parseQuantity("lots")).toBeUndefined();
  });

  test("summed CPU reads as cores", () => {
    expect(formatCPU("1500m")).toBe("1.5");
    expect(formatCPU("250m")).toBe("0.25");
  });

  test("summed memory reads in the largest binary unit", () => {
    expect(formatBytes("1536Mi")).toBe("1.5Gi");
    expect(formatBytes("20Gi")).toBe("20Gi");
    expect(formatBytes("512Mi")).toBe("512Mi");
  });

  test("a value that is not a quantity is shown as given", () => {
    expect(formatBytes("unknown")).toBe("unknown");
  });
});

const report: QuotaReport = {
  quota: { workspaces: 5, cpu: "8", memory: "16Gi", storage: "100Gi", gpu: 0 },
  used: { workspaces: 2, cpu: "3", memory: "6144Mi", storage: "30Gi", gpu: 0 },
};

describe("quota rows", () => {
  test("show used against the quota for each resource", () => {
    expect(quotaRows(report)).toEqual([
      { label: "Workspaces", used: "2", limit: "5", fraction: 0.4 },
      { label: "CPU", used: "3", limit: "8", fraction: 0.375 },
      { label: "Memory", used: "6Gi", limit: "16Gi", fraction: 0.375 },
      { label: "Disk", used: "30Gi", limit: "100Gi", fraction: 0.3 },
    ]);
  });

  test("include GPU only when the quota or usage has any", () => {
    const withGPU = { ...report, quota: { ...report.quota, gpu: 1 } };
    expect(quotaRows(withGPU).at(-1)).toEqual({
      label: "GPU",
      used: "0",
      limit: "1",
      fraction: 0,
    });
  });

  test("a quota lowered below usage shows a full meter", () => {
    const over = { ...report, quota: { ...report.quota, workspaces: 0 } };
    expect(quotaRows(over)[0]?.fraction).toBe(1);
  });
});

describe("sizes", () => {
  test("describe CPU, memory and GPUs", () => {
    const size = {
      name: "large",
      cpu: "4",
      memory: "8Gi",
      requests: { cpu: "2", memory: "8Gi" },
      gpu: 1,
    };
    expect(describeSize(size)).toBe("large: 4 CPU, 8Gi memory, 1 GPU");
    expect(describeSize({ ...size, gpu: 0 })).toBe("large: 4 CPU, 8Gi memory");
  });
});

describe("expiry", () => {
  const now = new Date("2026-12-12T10:00:00Z");

  test("a workspace with no expiry says so", () => {
    expect(describeExpiry(undefined, now)).toBe("No expiry");
  });

  test("a future expiry counts down in hours and minutes", () => {
    expect(describeExpiry("2026-12-12T13:20:00Z", now)).toBe("Stops in 3h 20m");
    expect(describeExpiry("2026-12-12T10:45:00Z", now)).toBe("Stops in 45m");
  });

  test("a past expiry says how long ago it stopped", () => {
    expect(describeExpiry("2026-12-10T10:00:00Z", now)).toBe("Stopped 2d ago");
  });
});

describe("time in state", () => {
  const now = new Date("2026-12-12T10:00:00Z");

  test("a running workspace says how long it has run", () => {
    expect(describeSince({ state: "running", since: "2026-12-12T07:55:00Z" }, now)).toBe(
      "Running for 2h 5m",
    );
  });

  test("an asleep workspace says how long it has slept", () => {
    expect(describeSince({ state: "suspended", since: "2026-12-09T10:00:00Z" }, now)).toBe(
      "Asleep for 3d",
    );
  });

  test("a running workspace says what keeps it awake", () => {
    expect(describeInUse({ state: "running", inUse: ["ssh", "remote-control"] })).toBe(
      "In use by SSH, Remote Control",
    );
    expect(describeInUse({ state: "running", inUse: ["task", "unknown"] })).toBe(
      "In use by a task",
    );
  });

  test("the image line says whether it follows the default and whether an update waits", () => {
    expect(describeImage({ followsDefault: true })).toBe("Default (latest release)");
    expect(describeImage({ followsDefault: false })).toBe("Pinned");
    expect(describeImage({ followsDefault: true, updatePending: true })).toBe(
      "Default (latest release). Update pending: it moves to the new image at its next start, or once nobody has used it for a while",
    );
  });

  test("an idle or stopped workspace says nothing about use", () => {
    expect(describeInUse({ state: "running" })).toBeNull();
    expect(describeInUse({ state: "suspended", inUse: ["ssh"] })).toBeNull();
  });

  test("a starting workspace or a missing time says nothing", () => {
    expect(describeSince({ state: "starting", since: "2026-12-12T09:00:00Z" }, now)).toBeNull();
    expect(describeSince({ state: "running" }, now)).toBeNull();
  });

  test("a clock behind the server never reads as negative", () => {
    expect(describeSince({ state: "running", since: "2026-12-12T10:00:30Z" }, now)).toBe(
      "Running for less than a minute",
    );
  });
});

describe("login changes", () => {
  const now = new Date("2026-12-12T10:00:00Z");

  test("a login that never changed says so", () => {
    expect(describeUpdated(undefined, now)).toBe("Never signed in");
  });

  test("a change says how long ago it happened", () => {
    expect(describeUpdated("2026-12-12T09:15:00Z", now)).toBe("Changed 45m ago");
    expect(describeUpdated("2026-12-12T10:00:20Z", now)).toBe("Changed less than a minute ago");
  });
});

describe("images", () => {
  test("a repository without a tag or digest needs a tag", () => {
    expect(needsTag("ghcr.io/harville-labs/hatch/workspace")).toBe(true);
    expect(needsTag("localhost:5000/workspace")).toBe(true);
  });

  test("a tagged or pinned image needs nothing more", () => {
    expect(needsTag("ghcr.io/harville-labs/hatch/workspace:v0.3.0")).toBe(false);
    expect(needsTag("ghcr.io/harville-labs/hatch/workspace@sha256:abc")).toBe(false);
  });

  test("an untagged repository is suggested with a colon to type the tag after", () => {
    expect(imageSuggestion("ghcr.io/harville-labs/hatch/workspace")).toBe(
      "ghcr.io/harville-labs/hatch/workspace:",
    );
    expect(imageSuggestion("debian:13")).toBe("debian:13");
  });
});

describe("polling", () => {
  test("is needed only while a workspace is starting", () => {
    const as = (state: Workspace["state"]): Workspace => ({
      name: "dev",
      state,
      image: "ghcr.io/harville-labs/hatch/workspace:v0.3.0",
      requests: { cpu: "500m", memory: "2Gi" },
      limits: { cpu: "1", memory: "2Gi" },
      disk: "10Gi",
      docker: false,
      desktop: false,
      requested: false,
      followsDefault: false,
      ssh: "ssh -p 22 dev@hatch.example.com",
    });
    expect(anyStarting([as("running"), as("suspended")])).toBe(false);
    expect(anyStarting([as("running"), as("starting")])).toBe(true);
  });
});

describe("sign-in problems", () => {
  test("come from the signin query parameter the callback sets", () => {
    expect(signInProblem(new URLSearchParams("signin=failed"))).toBe("failed");
    expect(signInProblem(new URLSearchParams("signin=unmapped"))).toBe("unmapped");
  });

  test("ignore any other value", () => {
    expect(signInProblem(new URLSearchParams("signin=<script>"))).toBeNull();
    expect(signInProblem(new URLSearchParams(""))).toBeNull();
  });
});
