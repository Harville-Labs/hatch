import type { CreateInput, Session, Template, WorkspaceSettings } from "./api.ts";
import { harnessLabel } from "./harnesses.ts";

export type CreateFields = {
  name: string;
  image: string;
  size: string;
  disk: string;
  ttl: string;
  idleTimeout: string;
  docker: boolean;
  desktop: boolean;
  arch: string;
  repo: string;
  branch: string;
  setup: string;
  /** The template's limit on what the workspace reaches. The form has no field for it. */
  egress: Template["egress"];
};

export function createFields(options: Session["options"]): CreateFields {
  return {
    name: "",
    image: "",
    size: options.defaultSize,
    disk: options.disk,
    ttl: "",
    idleTimeout: "",
    docker: false,
    desktop: false,
    arch: "",
    repo: "",
    branch: "",
    setup: "",
    egress: undefined,
  };
}

export function settingsBody(
  fields: CreateFields,
  remoteControl: string[] | undefined,
): WorkspaceSettings {
  const text = (value: string) => value.trim() || undefined;
  return {
    image: text(fields.image),
    size: fields.size || undefined,
    disk: text(fields.disk),
    ttl: text(fields.ttl),
    idleTimeout: text(fields.idleTimeout),
    docker: fields.docker || undefined,
    desktop: fields.desktop || undefined,
    arch: fields.arch || undefined,
    remoteControl,
    repo: text(fields.repo),
    branch: text(fields.branch),
    setup: text(fields.setup),
    egress: fields.egress,
  };
}

export function createBody(fields: CreateFields, remoteControl: string[] | undefined): CreateInput {
  return { name: fields.name.trim() || undefined, ...settingsBody(fields, remoteControl) };
}

/** The New page's fields, and the harness to pick, as a template saved them. */
export function fromTemplate(
  options: Session["options"],
  template: Template,
): { fields: CreateFields; harness: string } {
  const empty = createFields(options);
  return {
    fields: {
      ...empty,
      image: template.image ?? "",
      size: template.size ?? empty.size,
      disk: template.disk ?? empty.disk,
      ttl: template.ttl ?? "",
      idleTimeout: template.idleTimeout ?? "",
      docker: template.docker ?? false,
      desktop: template.desktop ?? false,
      arch: template.arch ?? "",
      repo: template.repo ?? "",
      branch: template.branch ?? "",
      setup: template.setup ?? "",
      egress: template.egress,
    },
    harness: template.remoteControl?.[0] ?? "",
  };
}

/**
 * The harnesses to send: the template's whole list while the form still shows its first one,
 * because the form picks only one and would otherwise drop the rest an agent saved over MCP.
 */
export function keepTemplateHarnesses(
  picked: string[] | undefined,
  saved: string[] | undefined,
): string[] | undefined {
  if (picked?.length === 1 && saved !== undefined && saved.length > 1 && saved[0] === picked[0]) {
    return saved;
  }
  return picked;
}

/** One line naming what a template makes, for its row. */
export function describeTemplate(template: Template): string {
  return [
    ...(template.remoteControl ?? []).map(harnessLabel),
    template.size,
    template.docker && "Docker",
    template.desktop && "Desktop",
    template.arch,
    template.egress && !template.egress.unlimited && "Limited internet",
    template.repo && repoName(template.repo) + (template.branch ? `@${template.branch}` : ""),
  ]
    .filter(Boolean)
    .join(" · ");
}

function repoName(repo: string): string {
  const last = repo.replace(/\/+$/, "").split(/[/:]/).pop() ?? repo;
  return last.replace(/\.git$/, "");
}
