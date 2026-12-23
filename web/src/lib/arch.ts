export const anyArch = "";

export function archChoices(available: readonly string[] | undefined): string[] {
  const arches = available ?? [];
  return arches.length > 1 ? [anyArch, ...arches] : [];
}

export function describeArch(arch: string): string {
  return arch === anyArch ? "Any node" : arch;
}
