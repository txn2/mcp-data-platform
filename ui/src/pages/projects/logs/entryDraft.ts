import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import type { EntryValue, EntryValueOf, Log, LogEntry } from "@/api/portal/hooks/logs";
import { newEntry, sentEntries, type Draft, type DraftEntry } from "@/components/attributes/attributeDraft";

// The values of an entry as its form holds them, and as they are sent.

function boxOf({ type, value, text }: EntryValue): DraftEntry {
  if (value === null) return newEntry();
  if (typeof value === "object") return newEntry(value.currency, String(value.amount));
  if (type === "yes_no") return newEntry("", value ? "yes" : "no");
  return newEntry("", type === "duration" ? text : String(value));
}

export const draftOf = (e: LogEntry): Draft => Object.fromEntries(e.values.map((v) => [v.field, [boxOf(v)]]));

/** An address, a number, a link and a person are sent as their text alone: an entry has no names for them. */
function sent(f: AttributeDefinition, entries: DraftEntry[] = []): EntryValueOf | null {
  const value = sentEntries({ ...f, multiple: false }, entries) as EntryValueOf | { value: string } | null;
  return value !== null && typeof value === "object" && "value" in value ? value.value : value;
}

/** The fields that are filled in. */
export const valuesOf = (fields: AttributeDefinition[], draft: Draft): Record<string, EntryValueOf> =>
  Object.fromEntries(fields.flatMap((f) => { const v = sent(f, draft[f.key]); return v === null ? [] : [[f.key, v]]; }));

const alike = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** The fields that are not as the entry has them: one that was emptied is cleared. The rest is not sent, since a value whose option is retired is kept and not taken again. */
export function patchOf(fields: AttributeDefinition[], draft: Draft, was: LogEntry): Record<string, EntryValueOf | null> {
  const before = draftOf(was);
  return Object.fromEntries(fields.flatMap((f) => { const v = sent(f, draft[f.key]); return alike(v, sent(f, before[f.key])) ? [] : [[f.key, v]]; }));
}

/** What puts back the values an entry had, of the ones that changed: a field that is filled in now and was empty is cleared. */
export function backTo(was: LogEntry, now: LogEntry): Record<string, EntryValueOf | null> {
  const [before, after] = [was, now].map((e) => new Map(e.values.map((v) => [v.field, v.value]))) as [Map<string, EntryValueOf | null>, Map<string, EntryValueOf | null>];
  const changed = [...new Set([...before.keys(), ...after.keys()])].filter((f) => !alike(before.get(f), after.get(f)));
  return Object.fromEntries(changed.map((f) => [f, before.get(f) ?? null]));
}

/** A connection the reader does not see is left as it is, and not filled in. */
export const isUnseen = (entry: LogEntry | undefined, field: string) => Boolean(entry?.values.some((v) => v.field === field && v.value === null));

/** The fields of a log that is not in use any more, from what the entry holds. */
export const fieldsOf = (log: Log | undefined, entry?: LogEntry): AttributeDefinition[] =>
  log?.fields.filter((f) => !f.retired) ?? (entry?.values ?? []).map(({ field, label, type, text, value }) => ({ id: field, key: field, label, type, visibility: "readers", options: type === "choice" ? [{ key: String(value), label: text, aliases: [] }] : [] }));
