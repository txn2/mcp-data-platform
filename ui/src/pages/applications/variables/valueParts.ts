import type { Values, Variable, VariableValue } from "@/api/applications/variables";

// How a variable's values are typed and shown (#3376). The server keeps one
// text for each environment. A secret stands in it by its name.

export const VALUE_MOST = 8_192;
export const NAME_MOST = 64;
export const ALL = "";

const WHOLE_SECRET = /^\{\{(?:secret|totp):([^{}]+)\}\}$/;

export interface Shown {
  /** The name of the secret, when the value is one secret and nothing else. */
  secret?: string;
  /** Text, which may name secrets in its middle. */
  text?: string;
}

export const readValue = (value: string): Shown => {
  const secret = WHOLE_SECRET.exec(value.trim())?.[1];
  return secret ? { secret } : { text: value };
};

export const cleanName = (text: string) => text.toUpperCase().replace(/[^A-Z0-9_]+/g, "_").replace(/^_+/, "");
export const checkName = (name: string) => (/^[A-Z][A-Z0-9_]*$/.test(name) ? "" : "Start with a letter. Use capital letters, numbers and _ only.");

export interface Line {
  /** Empty for all of them. */
  environments: string[];
  value?: VariableValue;
}

/** What each environment gets. Those that get the same stand together. */
export function linesOf({ values }: Variable, environments: string[]): Line[] {
  const of = new Map((values ?? []).map((v) => [v.environment, v]));
  const lines: Line[] = [];
  for (const environment of environments) {
    const value = of.get(environment) ?? of.get(ALL);
    const same = lines.find((l) => l.value?.value === value?.value);
    if (same) same.environments.push(environment);
    else lines.push({ environments: [environment], value });
  }
  return lines.length === 1 ? [{ ...lines[0]!, environments: [] }] : lines;
}

export const isMissing = (v: Variable, environments: string[]) => linesOf(v, environments).some((l) => !l.value);
export const goneSecrets = ({ values }: Variable) => (values ?? []).flatMap((v) => v.secrets ?? []).filter((s) => !s.exists).map((s) => s.name);

/** One value as it is edited. */
export interface Draft {
  kind: "text" | "secret" | "none";
  text: string;
  /** What stands for the secret in the value, as the server gave it: "{{secret:supplier-key}}". */
  secret: string | null;
}
export type Drafts = Record<string, Draft>;

/** `none` is no value of its own: the common one, where there is one. */
function draftOf(value: string | undefined, fallback: Draft["kind"]): Draft {
  if (value === undefined) return { kind: fallback, text: "", secret: null };
  const { secret, text = "" } = readValue(value);
  return secret ? { kind: "secret", text: "", secret: value.trim() } : { kind: "text", text, secret: null };
}

export function draftsOf(v: Variable | undefined, environments: string[]): Drafts {
  const of = new Map((v?.values ?? []).map((x) => [x.environment, x.value]));
  return { [ALL]: draftOf(of.get(ALL), v ? "none" : "text"), ...Object.fromEntries(environments.map((e) => [e, draftOf(of.get(e), "none")])) };
}

export const valuesFrom = (drafts: Drafts): Values =>
  Object.fromEntries(Object.entries(drafts).filter(([, d]) => d.kind !== "none").map(([environment, d]) => [environment, (d.kind === "secret" ? d.secret : d.text) ?? ""]));

/** "key = platform.env("SUPPLIER_KEY")" */
export const lineFor = (name: string) => {
  const last = name.toLowerCase().split("_").filter(Boolean).pop()?.replace(/^\d+/, "") || "value";
  return `${last} = platform.env("${name}")`;
};
