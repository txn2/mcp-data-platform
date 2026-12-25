import type { Arg } from "../args";
import { isValues } from "./draft";

// What is wrong with values that were written as JSON, in a sentence that names the place (#3443).

const SHORT = 80;
const cut = (text: string) => (text.length > SHORT ? `${text.slice(0, SHORT - 1)}…` : text);

/** `whole` asks for everything that is needed. Without it, only what is there is looked at. */
type Look = { whole: boolean };

const isBlank = (v: unknown) => v === undefined || v === null || (typeof v === "string" && !v.trim());

function limits({ kind, min, max }: Arg): string {
  const what = kind === "whole" ? "a whole number" : "a number";
  if (min !== undefined && max !== undefined) return `${what} from ${min} to ${max}`;
  if (min !== undefined) return `${what}, at least ${min}`;
  return max === undefined ? what : `${what}, at most ${max}`;
}

function wrongNumber(arg: Arg, v: unknown, at: string): string {
  if (typeof v !== "number") return `“${at}” has to be a number, without quotation marks.`;
  const fits = (arg.kind !== "whole" || Number.isInteger(v)) && v >= (arg.min ?? v) && v <= (arg.max ?? v);
  return fits ? "" : `“${at}” has to be ${limits(arg)}.`;
}

function wrongText(arg: Arg, v: unknown, at: string): string {
  if (typeof v !== "string") return `“${at}” has to be text, in quotation marks.`;
  if (arg.choices && !arg.choices.includes(v)) return `“${at}” can be ${arg.choices.join(", ")}.`;
  return "";
}

function wrongList({ item, needed }: Arg, v: unknown, at: string, look: Look): string {
  if (!Array.isArray(v)) return `“${at}” has to be a list, in [ ].`;
  if (needed && look.whole && v.length === 0) return `“${at}” needs at least one entry.`;
  return first(v.map((entry, i) => () => (item ? wrongValue(item, entry, `${at}[${i}]`, look) : "")));
}

function wrongObject({ fields = [] }: Arg, v: unknown, at: string, look: Look): string {
  if (!isValues(v)) return `“${at}” has to be an object, in { }.`;
  return fields.length ? wrongIn(fields, v, look, `${at}.`) : "";
}

function wrongValue(arg: Arg, v: unknown, at: string, look: Look): string {
  switch (arg.kind) {
    case "object": return wrongObject(arg, v, at, look);
    case "list": return wrongList(arg, v, at, look);
    case "yesno": return typeof v === "boolean" ? "" : `“${at}” has to be true or false.`;
    case "whole":
    case "number": return wrongNumber(arg, v, at);
    case "text": return wrongText(arg, v, at);
    default: return "";
  }
}

/** The first thing that is wrong. The others are not looked at. */
function first(checks: (() => string)[]): string {
  for (const check of checks) {
    const found = check();
    if (found) return found;
  }
  return "";
}

function wrongIn(args: Arg[], values: Record<string, unknown>, look: Look, before = ""): string {
  const unknown = Object.keys(values).find((k) => !args.some((a) => a.name === k));
  if (unknown !== undefined) return `“${cut(before + unknown)}” is not an argument of this tool.`;
  return first(args.map((a) => () => {
    const v = values[a.name];
    const at = cut(before + a.name);
    if (isBlank(v)) return a.needed && look.whole ? `“${at}” is needed.` : "";
    return wrongValue(a, v, at, look);
  }));
}

/** Reads the text, and says what is wrong with it. */
export function readValues(args: Arg[], text: string, look: Look): { values: Record<string, unknown>; problem: string } {
  let values: unknown;
  try {
    values = JSON.parse(text.trim() || "{}");
  } catch {
    return { values: {}, problem: "This is not valid JSON. Look for a missing comma or quotation mark." };
  }
  if (!isValues(values)) return { values: {}, problem: "Write the values as one object, in { }." };
  return { values, problem: wrongIn(args, values, look) };
}
