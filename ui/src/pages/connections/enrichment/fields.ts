import { FileCode, Pencil, User } from "lucide-react";

import type { PickItem } from "@/lib/picker";
import { readObject } from "@/pages/apis/operations/request";

// The fields of a sample answer and of the call, to choose from (#3466). An id
// is "r:store.id" for the answer, "a:event_id" for the call, "u:email" for the
// person, and "x:118" for a value that is always the same.

const MOST = 400;
const isGroup = (v: unknown): v is Record<string, unknown> => v !== null && typeof v === "object";

/** Every field with its value. Of a list only the first entry. */
export function flat(value: unknown, path = "", into: [string, unknown][] = []): [string, unknown][] {
  if (into.length > MOST || !isGroup(value)) return into;
  if (Array.isArray(value)) return value.length ? flat(value[0], `${path}[0]`, into) : into;
  for (const [key, v] of Object.entries(value)) {
    const at = path ? `${path}.${key}` : key;
    into.push([at, v]);
    flat(v, at, into);
  }
  return into;
}

export function valueAt(value: unknown, path: string): unknown {
  return path.replace(/\[(\d+)\]/g, ".$1").split(".").filter(Boolean).reduce<unknown>((v, key) => (isGroup(v) ? v[key] : undefined), value);
}

const PART = String.raw`[^\s.[\]"$]+(\[\d+\])*`;
const PATH = new RegExp(`^${PART}(\\.${PART})*$`);

/** "store.id" from "store.id", "$.store.id" or "$.response.store.id", or "". */
export function pathOf(text: string): string {
  const bare = text.trim().replace(/^\$\.(response\.)?/, "");
  return PATH.test(bare) ? bare : "";
}

const short = (v: unknown) => {
  const text = isGroup(v) ? JSON.stringify(v) : String(v);
  return text.length > 50 ? `${text.slice(0, 49)}…` : text;
};
const example = (path: string, v: unknown) => `For example ${short(v)}${path.includes("[0]") ? ". Only the first entry of the list" : ""}`;

const ANSWER = "From the answer";
const CALL = "From the call";
const OWN = "Your own";

const answerItem = ([path, v]: [string, unknown]): PickItem => ({ id: `r:${path}`, name: path, detail: example(path, v), group: ANSWER, icon: FileCode });

export const typedField = (text: string): PickItem | null => {
  const path = pathOf(text);
  return path ? { id: `r:${path}`, name: path, detail: "Typed. It is not in the sample answer", group: OWN, icon: FileCode } : null;
};

export const fieldItems = (answer: unknown): PickItem[] => flat(answer).map(answerItem);

const isNumber = (text: string) => /^-?\d+(\.\d+)?$/.test(text);
const sayAlways = (text: string) => (isNumber(text) ? `Always the same, as a number. For a text, write "${text}"` : "Always the same, as a text");
const single = ([, v]: [string, unknown]) => !isGroup(v);

/** A value: a field, or something typed that is always the same. */
export const typedValue = (text: string): PickItem | null => {
  const value = text.trim();
  if (value.startsWith("$.")) return typedField(value);
  return value ? { id: `x:${value}`, name: value, detail: sayAlways(value), group: OWN, icon: Pencil } : null;
};

export const valueItems = (answer: unknown, args: unknown): PickItem[] => [
  ...flat(answer).filter(single).map(answerItem),
  ...flat(args).filter(single).map(([path, v]): PickItem => ({ id: `a:${path}`, name: path, detail: example(path, v), group: CALL, icon: Pencil })),
  { id: "u:email", name: "Email address of the person", detail: "Who makes the call", group: "The person", icon: User },
];

/** A field that was chosen before, when the sample does not have it. */
export function itemOf(id: string): PickItem {
  const text = id.slice(2);
  if (id === "u:email") return { id, name: "Email address of the person", icon: User };
  if (id.startsWith("x:")) return { id, name: text, detail: sayAlways(text), icon: Pencil };
  return { id, name: text, detail: id.startsWith("a:") ? "A value of the call" : "A field of the answer", icon: FileCode };
}

/** How the server writes a chosen value. */
export function toParameter(id: string): unknown {
  const text = id.slice(2);
  if (id.startsWith("r:")) return `$.response.${text}`;
  if (id.startsWith("a:")) return `$.args.${text}`;
  if (id.startsWith("u:")) return `$.user.${text}`;
  if (isNumber(text)) return Number(text);
  return /^"[^]*"$/.test(text) ? text.slice(1, -1) : text;
}

const FROM: [string, string][] = [["$.response.", "r:"], ["$.args.", "a:"], ["$.user.", "u:"]];

/** The chosen value of a rule that is stored. */
export function fromParameter(value: unknown): string {
  if (typeof value !== "string") return `x:${typeof value === "number" ? value : JSON.stringify(value)}`;
  const known = FROM.find(([start]) => value.startsWith(start));
  if (known) return known[1] + value.slice(known[0].length);
  return `x:${isNumber(value) ? `"${value}"` : value}`;
}

/** The names that a query takes: `:store_id`, outside of texts and casts. */
export function namesIn(sql: string): string[] {
  const bare = sql.replace(/'(?:[^']|'')*'/g, "''").replace(/--[^\n]*/g, "").replace(/\/\*[^]*?\*\//g, "").replace(/::/g, " ");
  return [...new Set([...bare.matchAll(/:([A-Za-z_]\w*)/g)].map((m) => m[1]!))];
}

/** A field whose last part is the name, for a value that nobody chose yet. */
export const guessFor = (name: string, items: PickItem[]): string | undefined => items.find((i) => i.name.split(".").pop() === name)?.id;

export const readJson = (text: string): unknown => {
  try {
    return text.trim() ? (JSON.parse(text) as unknown) : undefined;
  } catch {
    return undefined;
  }
};

export const readArguments = (text: string): Record<string, unknown> => readObject(text) ?? {};
