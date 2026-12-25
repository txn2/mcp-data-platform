import type { PromptValue } from "@/api/prompts/types";

// The values a text asks for, written {{name}} in it (#3429).

export const LONGEST_VALUE = 60;
const NAME = /^[a-zA-Z_]\w*$/;
const PLACE = /\{\{([^{}\n]+)\}\}/g;
const SINGLE = /(?<!\{)\{([a-zA-Z_]\w*)\}(?!\})/g;

export type Helps = Record<string, { description: string; required: boolean }>;

const mark = (name: string) => `{{${name}}}`;
const once = (names: string[]) => [...new Set(names)];
const found = (text: string, pattern: RegExp) => once([...text.matchAll(pattern)].map((m) => m[1]!));

/** The values of a text, in its order. One from an earlier release may have a name that is not allowed today. */
export const valuesIn = (text: string, known: string[] = []) => found(text, PLACE).filter((n) => NAME.test(n) || known.includes(n));

/** Words in single braces. They stay in the text as they are. */
export function wordsInBraces(text: string, known: string[] = []): string[] {
  const values = valuesIn(text, known);
  return found(text, SINGLE).filter((n) => !values.includes(n));
}

/** The name a value gets from what somebody typed: "Last year" is last_year. */
export const keyOf = (typed: string) => typed.trim().toLowerCase().normalize("NFD").replace(/[^\w\s-]/g, "").replace(/[\s-]+/g, "_").replace(/^(\d)/, "_$1").slice(0, LONGEST_VALUE);

/** What stands in {{ }} and is no value yet, such as {{ last year }}. */
export const notYetValues = (text: string, known: string[] = []) => found(text, PLACE).filter((n) => !NAME.test(n) && !known.includes(n) && keyOf(n) !== "");

/** Gives a value another name at each of its places, or takes it out of the text. */
export const swapValue = (text: string, name: string, to: string) => text.split(mark(name)).join(to && mark(to));

/** A word in single braces becomes a value. */
export const askFor = (text: string, word: string) => text.replace(SINGLE, (all, name: string) => (name === word ? mark(name) : all));

export const placeOf = mark;

/** The values as they are saved: those in the text, with what is known of each. */
export const describe = (text: string, helps: Helps): PromptValue[] =>
  valuesIn(text, Object.keys(helps)).map((name) => ({ name, description: helps[name]?.description.trim() ?? "", required: helps[name]?.required ?? true }));

/** How many characters two texts share, counted from where `at` starts. */
function alike(a: string, b: string, most: number, at: (text: string, i: number) => string | undefined): number {
  let n = 0;
  while (n < most && at(a, n) === at(b, n)) n++;
  return n;
}

/**
 * Puts a value back that was taken out, at the places it had in `before`, and
 * keeps what was typed since. A place inside what was typed over is lost.
 */
export function putBack(before: string, name: string, now: string): string {
  const parts = before.split(mark(name));
  const without = parts.join("");
  const most = Math.min(without.length, now.length);
  const start = alike(without, now, most, (t, i) => t[i]);
  const end = alike(without, now, most - start, (t, i) => t[t.length - 1 - i]);
  let at = 0;
  const places = parts.slice(0, -1).map((part) => (at += part.length));
  const back = places
    .filter((p) => p <= start || p >= without.length - end)
    .map((p) => (p <= start ? p : p + now.length - without.length))
    .reduceRight((text, p) => text.slice(0, p) + mark(name) + text.slice(p), now);
  return back === now ? now + mark(name) : back;
}
