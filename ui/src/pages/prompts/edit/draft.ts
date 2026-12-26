import type { PromptDetail, PromptFields, PromptScope, PromptValue } from "@/api/prompts/types";
import { describe, valuesIn, type Helps } from "./values";

// What is typed on the page of a new or a changed prompt, and what of it is
// sent (#3429, #3451).

export interface Draft {
  title: string;
  /** The name for assistants, once somebody chose it. Until then it is made from the title. */
  code: string | null;
  description: string;
  text: string;
  /** What is known of each value, also of one that is not in the text now. */
  helps: Helps;
  /** "" is none, "new:<name>" one that is made with the prompt. */
  group: string;
  groupName: string;
  tags: string[];
  category: string;
  files: { id: string; name: string }[];
  note: string;
  scope: PromptScope;
  personas: string[];
  owner: string;
  keep: boolean;
  enabled: boolean;
  approve: boolean;
}

export const blank = (admin: boolean, me: string): Draft => ({
  title: "", code: null, description: "", text: "", helps: {}, group: "", groupName: "", tags: [], category: "", files: [], note: "",
  scope: admin ? "global" : "personal", personas: [], owner: me, keep: true, enabled: true, approve: false,
});

const helpsOf = (values: PromptValue[]): Helps => Object.fromEntries(values.map(({ name, description, required }) => [name, { description, required }]));

/** A saved prompt, as it is written on. */
export function draftOf(p: PromptDetail): Draft {
  return {
    title: p.display_name || p.name, code: p.name, description: p.description, text: p.content, helps: helpsOf(p.arguments), group: p.collection_id ?? "", groupName: p.collection ?? "", tags: p.tags, category: p.category, files: [], note: "",
    scope: p.scope, personas: p.personas, owner: p.owner, keep: true, enabled: p.enabled, approve: false,
  };
}

const LONGEST_CODE = 128;

/** "Weekly sales summary" is weekly-sales-summary. */
export const codeFrom = (title: string) =>
  title.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, LONGEST_CODE).replace(/-+$/, "");

export const codeOf = (d: Draft) => d.code ?? codeFrom(d.title);

/** Why assistants cannot use this name, or "". */
export function codeProblem(code: string): string {
  const length = [...code].length;
  if (length > LONGEST_CODE) return `The name for assistants can have up to ${LONGEST_CODE} characters. Remove ${length - LONGEST_CODE}.`;
  return /^[a-z0-9][a-z0-9_-]*$/.test(code) ? "" : "Use only lowercase letters, numbers, - and _.";
}

export const valuesOf = (d: Draft) => describe(d.text, d.helps);
export const namesOf = (d: Draft) => valuesIn(d.text, Object.keys(d.helps));

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Everything that is saved, in the words of the server. */
const all = (d: Draft) => ({
  name: codeOf(d), display_name: d.title.trim(), description: d.description.trim(), content: d.text, arguments: valuesOf(d), collection_id: d.group, tags: d.tags, category: d.category,
  scope: d.scope, personas: d.scope === "persona" ? d.personas : [], owner: d.owner, enabled: d.enabled,
}) satisfies PromptFields;

const FOR_ADMINS = ["scope", "personas", "owner", "enabled"];

const only = (fields: PromptFields, keep: (name: string) => boolean): PromptFields => Object.fromEntries(Object.entries(fields).filter(([name]) => keep(name)));

/** What a new prompt is made with. */
export const newFields = (d: Draft, admin: boolean): PromptFields => ({ ...only(all(d), (name) => admin || !FOR_ADMINS.includes(name)), files: d.files.map((f) => f.id) });

/** What is different from the saved prompt. Personas go with their scope, and the owner with what the earlier one keeps. */
export function changedFields(d: Draft, saved: Draft, admin: boolean): PromptFields {
  const [now, was] = [all(d), all(saved)];
  const differs = (name: string) => !same(now[name as keyof typeof now], was[name as keyof typeof was]);
  const people = differs("scope") || differs("personas");
  const fields = only(now, (name) => (name === "scope" || name === "personas" ? people : differs(name)) && (admin || !FOR_ADMINS.includes(name)));
  return {
    ...fields,
    ...(fields.owner !== undefined && { keep_access: d.keep }),
    ...(d.note.trim() && { note: d.note.trim() }),
    ...(d.approve && newText(fields) && { approve_text: true }),
  };
}

export const newText = (fields: PromptFields) => fields.content !== undefined || fields.arguments !== undefined;

/** A draft as text, to compare it with what somebody else saved. */
export const asText = (d: Draft) => [`Name: ${d.title}`, `Description: ${d.description || "none"}`, "", d.text].join("\n");
