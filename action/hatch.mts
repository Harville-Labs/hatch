import { spawnSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { join } from "node:path";

const inputs = [
  "url",
  "name",
  "image",
  "size",
  "disk",
  "ttl",
  "arch",
  "docker",
  "desktop",
  "remote-control",
  "wait",
  "wait-minutes",
];

function input(name: string): string {
  return process.env[`INPUT_${name.toUpperCase()}`] ?? "";
}

function hatch(command: "create" | "delete", env: Record<string, string>): void {
  const run = spawnSync("sh", [join(import.meta.dirname, "hatch.sh"), command], {
    env: { ...process.env, ...env },
    stdio: "inherit",
  });
  process.exitCode = run.status ?? 1;
}

if (process.env.STATE_isPost === "true") {
  const name = process.env.STATE_name ?? "";
  if (input("keep") === "true") {
    process.stdout.write(`hatch: keeping workspace ${name} for hand-off\n`);
  } else if (name !== "") {
    hatch("delete", { HATCH_URL: input("url"), HATCH_NAME: name });
  }
} else {
  appendFileSync(process.env.GITHUB_STATE ?? "/dev/null", "isPost=true\n");
  const env: Record<string, string> = {};
  for (const name of inputs) {
    env[`HATCH_${name.toUpperCase().replaceAll("-", "_")}`] = input(name);
  }
  hatch("create", env);
}
