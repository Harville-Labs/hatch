import { expect, test } from "vitest";
import type { Session } from "./api.ts";
import {
  createBody,
  createFields,
  describeTemplate,
  fromTemplate,
  keepTemplateHarnesses,
  settingsBody,
} from "./create.ts";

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

test("repo, branch and setup are sent trimmed, and left out when empty", () => {
  const body = createBody(
    {
      ...createFields(options),
      repo: " https://github.com/org/app.git ",
      branch: "main",
      setup: " npm ci ",
    },
    undefined,
  );
  expect(body).toMatchObject({
    repo: "https://github.com/org/app.git",
    branch: "main",
    setup: "npm ci",
  });
  expect(createBody(createFields(options), undefined).repo).toBeUndefined();
});

test("a template's settings drop the workspace name", () => {
  expect(
    settingsBody({ ...createFields(options), name: "dev", repo: "r" }, ["codex"]),
  ).not.toHaveProperty("name");
});

test("a template fills the New page and picks its harness", () => {
  const { fields, harness } = fromTemplate(options, {
    name: "app",
    size: "large",
    docker: true,
    remoteControl: ["codex"],
    repo: "https://github.com/org/app.git",
    setup: "make",
  });
  expect(fields).toMatchObject({
    name: "",
    size: "large",
    disk: "20Gi",
    docker: true,
    repo: "https://github.com/org/app.git",
    setup: "make",
  });
  expect(harness).toBe("codex");
  expect(fromTemplate(options, { name: "plain" }).fields).toEqual(createFields(options));
});

test("a template's limit on what it reaches survives the form, which has no field for it", () => {
  const template = { name: "app", egress: { allow: ["pypi.org"] } };
  const { fields } = fromTemplate(options, template);
  expect(createBody(fields, undefined).egress).toEqual({ allow: ["pypi.org"] });
  expect(settingsBody(fields, undefined).egress).toEqual({ allow: ["pypi.org"] });
  expect(describeTemplate(template)).toBe("Limited internet");
});

test("a template's row names its app, size and repository", () => {
  expect(describeTemplate({
    name: "app",
    remoteControl: ["claude"],
    size: "large",
    repo: "git@github.com:org/app.git",
    branch: "dev",
  })).toBe("Claude · large · app@dev");
  expect(describeTemplate({ name: "bare" })).toBe("");
});

test("a template's idle timeout is sent, and survives saving it again", () => {
  const { fields } = fromTemplate(options, { name: "app", idleTimeout: "never" });
  expect(createBody(fields, undefined).idleTimeout).toBe("never");
  expect(settingsBody(fields, undefined).idleTimeout).toBe("never");
});

test("a template's harnesses are all kept while the form shows its first", () => {
  expect(keepTemplateHarnesses(["claude"], ["claude", "codex"])).toEqual(["claude", "codex"]);
});

test("the picked harness is sent once the person picks another, or without a template", () => {
  expect(keepTemplateHarnesses(["codex"], ["claude", "codex"])).toEqual(["codex"]);
  expect(keepTemplateHarnesses(["claude"], undefined)).toEqual(["claude"]);
  expect(keepTemplateHarnesses(undefined, ["claude", "codex"])).toBeUndefined();
});
