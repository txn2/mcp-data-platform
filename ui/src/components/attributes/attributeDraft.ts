import type { AttributeChanges, AttributeGroupView, AttributeValue, AttributeView } from "@/api/portal/hooks/attributes";
import { attributeRef, LABELED_TYPES } from "./attributeFormat";

// What a person has changed in an Attributes card and not saved: the entries
// of each attribute they touched. An attribute left alone is not sent, so a
// save never rewrites what someone else set meanwhile.

/** One entry as its boxes hold it. */
export interface DraftEntry {
  /** Tells entries apart while they are edited. */
  row: number;
  text: string;
  label: string;
  currency: string;
}

export type Draft = Record<string, DraftEntry[]>;

/** The parts of an attribute an editor reads: an item's, or a definition's for a new project. */
export type EditableAttribute = Pick<AttributeView, "key" | "label" | "help" | "type" | "visibility" | "multiple" | "required" | "unit" | "currency" | "options">;

let rows = 0;
export const newEntry = (currency = "", text = ""): DraftEntry => ({ row: ++rows, text, label: "", currency });

/** entryOf is a stored value as its boxes hold it. */
function entryOf(view: AttributeView, v: AttributeValue): DraftEntry {
  const { label = "", text = "", value } = v;
  const base = { row: ++rows, label, currency: view.currency ?? "" };
  if (view.type === "money" && typeof value === "object") return { ...base, text: text.replace(/\s+[A-Z]{3}$/, ""), currency: value.currency };
  return { ...base, text: typed(view, value, text) };
}

/** typed is a value as it is typed: a yes or no, an option's key, a number without its unit. */
function typed(view: AttributeView, value: AttributeValue["value"], text: string): string {
  if (view.type === "yes_no") return value ? "yes" : "no";
  if (view.type === "choice") return String(value ?? "");
  return view.unit && text.endsWith(view.unit) ? text.slice(0, -view.unit.length).trim() : text;
}

/** heldEntries is what an item holds for an attribute, as entries to edit. A value the reader cannot see is not one. */
export function heldEntries(view: AttributeView): DraftEntry[] {
  return view.values.filter((v) => !v.hidden).map((v) => entryOf(view, v));
}

/** sentValue is one entry in the form the server reads. */
function sentValue(a: EditableAttribute, e: DraftEntry): unknown {
  const text = e.text.trim();
  if (a.type === "money") return { amount: text, currency: e.currency.trim() };
  if (a.type === "yes_no") return text === "yes";
  if (LABELED_TYPES.includes(a.type)) return { value: text, label: e.label.trim() };
  return text;
}

/** sentEntries is an attribute's new value, null to clear it. */
export function sentEntries(a: EditableAttribute, entries: DraftEntry[]): unknown {
  const values = entries.filter((e) => e.text.trim() !== "").map((e) => sentValue(a, e));
  if (values.length === 0) return null;
  return a.multiple ? values : values[0];
}

/** groupChanges is what saving a group sends: the attributes touched in it. */
export function groupChanges(group: AttributeGroupView, draft: Draft): AttributeChanges {
  const set: Record<string, unknown> = {};
  for (const a of group.attributes) {
    const entries = draft[attributeRef(group.key, a.key)];
    if (entries) set[a.key] = sentEntries(a, entries);
  }
  return { [group.key]: set };
}

/**
 * refusedAttribute is the attribute a refusal is about: the server starts it
 * with the attribute's label. The longest label wins, so Email address is not
 * taken for Email.
 */
export function refusedAttribute(message: string, group: Pick<AttributeGroupView, "attributes">): string | undefined {
  const named = group.attributes.filter((a) => message.startsWith(`${a.label} `) || message.startsWith(`${a.label}:`));
  return named.reduce<AttributeView | undefined>((best, a) => (!best || a.label.length > best.label.length ? a : best), undefined)?.key;
}
