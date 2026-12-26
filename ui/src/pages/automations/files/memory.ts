import type { MemoryValues } from "@/api/automations/files";
import { formatBytes } from "@/lib/format";

// The memory of an automation, one row for each value, so that a person can
// put one of them right without writing it all as text.

export type Kind = "text" | "number" | "day" | "yes" | "group" | "empty";

export const KINDS: { value: Kind; label: string }[] = [
  { value: "text", label: "Text" },
  { value: "number", label: "Number" },
  { value: "day", label: "Day" },
  { value: "yes", label: "Yes or no" },
  { value: "group", label: "List or group" },
  { value: "empty", label: "Empty" },
];

export interface ValueRow {
  id: number;
  name: string;
  kind: Kind;
  text: string;
}

export const MOST_BYTES = 65_536;

const DAY = /^\d{4}-\d{2}-\d{2}$/;

const PLAIN: Partial<Record<string, Kind>> = { number: "number", boolean: "yes", object: "group" };

export function kindOf(value: unknown): Kind {
  if (value === null) return "empty";
  return PLAIN[typeof value] ?? (DAY.test(String(value)) ? "day" : "text");
}

let made = 0;
export const newRow = (name = "", kind: Kind = "text", text = ""): ValueRow => ({ id: ++made, name, kind, text });

const textOf = (value: unknown, kind: Kind) => (kind === "group" ? JSON.stringify(value, null, 2) : kind === "empty" ? "" : String(value));

export const rowsOf = (values: MemoryValues): ValueRow[] =>
  Object.entries(values).map(([name, value]) => {
    const kind = kindOf(value);
    return newRow(name, kind, textOf(value, kind));
  });

const NUMBER = /^-?(\d+|\d{1,3}(,\d{3})+)(\.\d+)?$/;
const plain = (text: string) => text.trim().replace(/,/g, "");
/** Numbers this long lose their last digits. */
const loses = (digits: string) => digits.replace(/^-|\.\d+$/g, "").length > 15 && !Number.isSafeInteger(Number(digits));

/** "" for what fits a number. */
export function wrongNumber(text: string): string {
  const typed = text.trim();
  if (!NUMBER.test(typed)) return /^-?\d+,\d+$/.test(typed) ? "Type a number with a point, such as 1.5." : "Type a number, such as 12 or 0.5.";
  return loses(plain(typed)) ? "This number is too long to be kept exactly. Choose Text as its kind." : "";
}

const TOKENS = /"(?:[^"\\]|\\.)*"(\s*:)?|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|[{}[\]]|\n/g;

/** What reading the text would change without a word: long numbers, and a name that is there twice. */
function lost(text: string): string {
  let line = 1;
  const open: Set<string>[] = [];
  const name = (token: string): string => {
    const key = token.slice(0, token.lastIndexOf('"') + 1);
    const names = open[open.length - 1];
    if (names?.has(key)) return `Line ${line}: the name ${key} is there twice.`;
    names?.add(key);
    return "";
  };
  const read = (token: string, isName: boolean): string => {
    if (token === "\n") line += 1;
    else if (token === "{" || token === "[") open.push(new Set());
    else if (token === "}" || token === "]") open.pop();
    else if (isName) return name(token);
    else if (!token.startsWith('"') && loses(token)) return `Line ${line}: this number is too long to be kept exactly. Put it in quotation marks.`;
    return "";
  };
  for (const found of text.matchAll(TOKENS)) {
    const wrong = read(found[0], found[1] !== undefined);
    if (wrong) return wrong;
  }
  return "";
}

/** Where a browser says that the text cannot be read. */
function placeOf(message: string, text: string): number {
  const at = /position (\d+)/.exec(message)?.[1];
  if (at !== undefined) return Number(at);
  const [, line, column] = /line (\d+) column (\d+)/.exec(message) ?? [];
  if (!line) return text.length;
  return text.split("\n").slice(0, Number(line) - 1).join("\n").length + Number(column);
}

function unreadable(text: string, message: string): string {
  const at = placeOf(message, text);
  const line = text.slice(0, at).split("\n").length;
  if (at >= text.trimEnd().length) return `Something is missing at the end, in line ${line}: a bracket or a quotation mark.`;
  const near = text.slice(at, at + 12).split("\n")[0];
  return `Line ${line} is not right, near ${near}. Often a comma or a quotation mark is missing before it, or there is one comma too many.`;
}

function read(text: string): { value?: unknown; wrong: string } {
  try {
    return { value: JSON.parse(text), wrong: lost(text) };
  } catch (err) {
    return { wrong: unreadable(text, err instanceof Error ? err.message : "") };
  }
}

/** "" for a list or a group. */
export function wrongGroup(text: string): string {
  const { value, wrong } = read(text);
  return wrong || (typeof value === "object" && value !== null ? "" : "Start with [ for a list or { for a group.");
}

/** "" for the whole memory as text. */
export function wrongText(text: string): string {
  if (!text.trim()) return "Type at least { and }.";
  const { value, wrong } = read(text);
  return wrong || (typeof value === "object" && value !== null && !Array.isArray(value) ? tooLarge(value as MemoryValues) : "It has to start with { and have a name before each value.");
}

export const wrongName = (rows: ValueRow[], row: ValueRow): string => (rows.some((r) => r.id !== row.id && r.name.trim() === row.name.trim()) ? "Another value has this name." : "");

const WRONG: Partial<Record<Kind, (text: string) => string>> = { number: wrongNumber, group: wrongGroup, day: (text) => (DAY.test(text) ? "" : "Choose a day.") };
export const wrongValue = ({ kind, text }: ValueRow): string => WRONG[kind]?.(text) ?? "";

const VALUE: Record<Kind, (text: string) => unknown> = {
  text: (t) => t,
  day: (t) => t,
  number: (t) => Number(plain(t)),
  yes: (t) => t === "true",
  group: (t) => JSON.parse(t) as unknown,
  empty: () => null,
};

/** The rows as one memory, or null while something in them is wrong. */
export function valuesOf(rows: ValueRow[]): MemoryValues | null {
  if (rows.some((r) => !r.name.trim() || wrongName(rows, r) || wrongValue(r))) return null;
  return Object.fromEntries(rows.map((r) => [r.name.trim(), VALUE[r.kind](r.text)]));
}

/** What a value becomes when its kind is changed. What was typed stays where it fits. */
export function turned(row: ValueRow, kind: Kind): ValueRow {
  const start: Partial<Record<Kind, string>> = { yes: /^(true|yes|1)$/i.test(row.text) ? "true" : "false", empty: "" };
  const fits = !WRONG[kind]?.(row.text);
  const blank: Partial<Record<Kind, string>> = { group: "[]", day: "" };
  return { ...row, kind, text: start[kind] ?? (fits ? row.text : (blank[kind] ?? row.text)) };
}

export const sizeOf = (values: MemoryValues): number => new Blob([JSON.stringify(values)]).size;

export function tooLarge(values: MemoryValues): string {
  const size = sizeOf(values);
  return size > MOST_BYTES ? `This is ${formatBytes(size)}, and 64 KB is the most. Take ${formatBytes(size - MOST_BYTES)} out. A table is better kept in a file.` : "";
}

const said = (values: MemoryValues, name: string) => (name in values ? JSON.stringify(values[name]) : "Not there");

/** The values that are not the same in both. */
export const differences = (theirs: MemoryValues, mine: MemoryValues): { name: string; theirs: string; mine: string }[] =>
  [...new Set([...Object.keys(theirs), ...Object.keys(mine)])].map((name) => ({ name, theirs: said(theirs, name), mine: said(mine, name) })).filter((d) => d.theirs !== d.mine);
