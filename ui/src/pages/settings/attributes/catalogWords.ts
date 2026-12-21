import type { AlikeName } from "@/api/portal/hooks/attributeAdmin";
import { ApiError } from "@/api/admin/client";
import type { AttributeDefinition, AttributeGroup, AttributeKind } from "@/api/portal/hooks/attributes";
import { KINDS, TYPE_LABEL } from "@/components/attributes/attributeFormat";

/** counted is a number of things as a person reads it: "1 project", "14 projects". */
export function counted(n: number, kinds: AttributeKind[]): string {
  const of = kinds.length === 1 ? KINDS[kinds[0]!] : undefined;
  const one = of?.noun ?? "item";
  const many = of?.nouns ?? "items";
  return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

/** typeWords is an attribute's type, with "several" for one that holds more than one value. */
export const typeWords = (a: Pick<AttributeDefinition, "type" | "multiple">) => `${TYPE_LABEL[a.type]}${a.multiple ? ", several" : ""}`;

/** optionWords is a choice's options in one line: the ones offered, then how many are retired. */
export function optionWords(a: Pick<AttributeDefinition, "options">): string {
  const options = a.options ?? [];
  const offered = options.filter((o) => !o.retired).map((o) => o.label);
  const retired = options.length - offered.length;
  return [offered.join(", "), retired ? `${retired} retired` : ""].filter(Boolean).join(" · ");
}

/** appliesWords is which items carry a group. */
export function appliesWords(g: Pick<AttributeGroup, "kinds" | "on_every_project">): string {
  if (g.kinds.length === 0) return "";
  const nouns = g.kinds.map((k) => (k === "resource_folder" ? "resource folders" : k === "knowledge_page" ? "knowledge pages" : KINDS[k].nouns));
  const others = nouns.filter((_, i) => g.kinds[i] !== "project");
  if (g.on_every_project) return others.length === 0 ? "On every project" : `On every project, and on ${listed(others)} that add it`;
  return `On ${listed(nouns)} that add it`;
}

/** listed is words as a sentence lists them: "a, b and c". */
export function listed(words: string[]): string {
  return words.length < 2 ? (words[0] ?? "") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
}

/** alikeNames is the names in use that a refused name looks like, undefined for any other refusal. */
export function alikeNames(e: unknown): AlikeName[] | undefined {
  if (!(e instanceof ApiError) || e.status !== 409) return undefined;
  const names = (e.body as { names?: AlikeName[] } | undefined)?.names;
  return names && names.length > 0 ? names : undefined;
}

/** moved is keys with one put where another is. */
export function moved(keys: string[], key: string, to: string): string[] {
  const from = keys.indexOf(key);
  const at = keys.indexOf(to);
  if (from < 0 || at < 0) return keys;
  const rest = keys.filter((k) => k !== key);
  return [...rest.slice(0, at), key, ...rest.slice(at)];
}
