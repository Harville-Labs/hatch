export type KeyLine =
  | { kind: "empty" }
  | { kind: "key"; type: string; comment: string }
  | { kind: "problem"; message: string }
  | { kind: "private"; message: string };

const keyTypes = new Set([
  "ssh-ed25519",
  "ssh-rsa",
  "ecdsa-sha2-nistp256",
  "ecdsa-sha2-nistp384",
  "ecdsa-sha2-nistp521",
  "sk-ssh-ed25519@openssh.com",
  "sk-ecdsa-sha2-nistp256@openssh.com",
]);

const base64 = /^[A-Za-z0-9+/]+={0,2}$/;

export function summarizeKeyLine(text: string): KeyLine {
  const line = text.trim();
  if (line === "") return { kind: "empty" };
  if (line.includes("PRIVATE KEY")) {
    return {
      kind: "private",
      message: "That is a private key. Keep it on your computer and paste the .pub file instead.",
    };
  }
  if (/[\r\n]/.test(line)) return { kind: "problem", message: "Paste one key, on one line." };
  const [type = "", body = "", ...comment] = line.split(/\s+/);
  if (!keyTypes.has(type)) {
    return {
      kind: "problem",
      message:
        "A public key line starts with its type, such as ssh-ed25519. Leave out any options before it.",
    };
  }
  if (!base64.test(body)) {
    return { kind: "problem", message: `The key after ${type} is missing or cut off.` };
  }
  return { kind: "key", type, comment: comment.join(" ") };
}

const envName = /^[A-Za-z_][A-Za-z0-9_]*$/;

export function envNameProblem(name: string): string | null {
  if (name === "" || envName.test(name)) return null;
  if (/^[0-9]/.test(name)) return "A name can't start with a digit.";
  return "Use letters, digits and underscores only, such as GH_TOKEN.";
}

export type QuickPick = { name: string; hint: string };

export const quickPicks: QuickPick[] = [
  { name: "ANTHROPIC_API_KEY", hint: "An Anthropic API key for Claude Code and other agents." },
  {
    name: "CLAUDE_CODE_OAUTH_TOKEN",
    hint: "Run `claude setup-token` on a computer with a browser and paste the token it prints.",
  },
  { name: "OPENAI_API_KEY", hint: "An OpenAI API key for Codex and other agents." },
  { name: "GH_TOKEN", hint: "A GitHub token for gh and git over HTTPS." },
];
