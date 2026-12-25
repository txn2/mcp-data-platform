// Where something is in the body of a request: order.id, items[0].id
// (internal/webhook/jsonpath). [*] stands for every entry of a list.

const STEP = /\.[^.[\]]+|\[\d+\]|\[\*\]|\['[^']+'\]|\["[^"]+"\]/y;

/** With the start that stands for the body. */
function fromBody(typed: string): string {
  if (typed.startsWith("$")) return typed.slice(1);
  return typed.startsWith("[") ? typed : `.${typed}`;
}

/** "$.order.id" for order.id, or "" when it is no path. */
export function readPath(text: string, star = false): string {
  const typed = text.trim();
  if (!typed || typed === "$") return typed;
  const rest = fromBody(typed);
  // A name with a space in it needs its brackets: ['order id'].
  if (/\s/.test(rest.replace(/\[(['"]).*?\1\]/g, ""))) return "";
  let at = 0;
  while (at < rest.length) {
    STEP.lastIndex = at;
    const step = STEP.exec(rest)?.[0];
    if (!step || (step === "[*]" && !star)) return "";
    at += step.length;
  }
  return `$${rest}`;
}

/** The path as people write it: order.id. */
export const sayPath = (path: string): string => (path === "$" ? "The whole body" : path.replace(/^\$\.?/, ""));

export interface PathAt {
  path: string;
  value: unknown;
  list: boolean;
}

const DEEPEST = 6;
const MOST = 400;
const memberOf = (key: string) => (/^[A-Za-z0-9_-]+$/.test(key) ? `.${key}` : `['${key}']`);

/** Every field of a value, and every list in it. What is inside a list is not looked at. */
export function pathsIn(value: unknown, path = "$", deep = 0, found: PathAt[] = []): PathAt[] {
  if (deep > DEEPEST || found.length >= MOST) return found;
  if (Array.isArray(value)) found.push({ path, value, list: true });
  else if (value && typeof value === "object") for (const [key, inside] of Object.entries(value)) pathsIn(inside, path + memberOf(key), deep + 1, found);
  else found.push({ path, value, list: false });
  return found;
}

const KEYS = /\.([^.[\]]+)|\[(\d+|\*)\]|\['([^']+)'\]|\["([^"]+)"\]/g;

/** What is at the path, or undefined. The first entry stands for every one of a list. */
export function valueAt(value: unknown, path: string): unknown {
  let now: unknown = value;
  for (const [, name, index, quoted, double] of path.replace(/^\$/, "").matchAll(KEYS)) {
    if (now === null || typeof now !== "object") return undefined;
    const key = name ?? quoted ?? double ?? (index === "*" ? "0" : index) ?? "";
    now = Object.prototype.hasOwnProperty.call(now, key) ? (now as Record<string, unknown>)[key] : undefined;
  }
  return now;
}

const SHOWN = 80;

export function sayValue(value: unknown): string {
  if (Array.isArray(value)) return `A list with ${value.length} ${value.length === 1 ? "entry" : "entries"}`;
  return value === null ? "Empty" : String(value).slice(0, SHOWN);
}
