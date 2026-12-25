// Numbers, lengths of time and sizes as a person types them (#3269). A value is
// held in the base unit, seconds or bytes, and shown as a number and a unit.

export interface Unit {
  id: string;
  /** How many of the base unit one of these is. */
  size: number;
  one: string;
  many: string;
}

export const DURATION: Unit[] = [
  { id: "s", size: 1, one: "second", many: "seconds" },
  { id: "m", size: 60, one: "minute", many: "minutes" },
  { id: "h", size: 3600, one: "hour", many: "hours" },
  { id: "d", size: 86_400, one: "day", many: "days" },
  { id: "w", size: 604_800, one: "week", many: "weeks" },
];

// Powers of 1024, as the server counts them and lib/format shows them.
export const SIZE: Unit[] = [
  { id: "KB", size: 1024, one: "KB", many: "KB" },
  { id: "MB", size: 1024 ** 2, one: "MB", many: "MB" },
  { id: "GB", size: 1024 ** 3, one: "GB", many: "GB" },
  { id: "TB", size: 1024 ** 4, one: "TB", many: "TB" },
];

export const showNumber = (n: number): string => n.toLocaleString("en-US", { maximumFractionDigits: 3 });

/** What was typed, as a number: 100,000 and 100 000 are one hundred thousand,
 * and 1,5 is one and a half. NaN when it is not a number. */
export function parseNumber(text: string): number {
  let t = text.trim();
  if (/^-?\d{1,3}([, ]\d{3})+(\.\d+)?$/.test(t)) t = t.replace(/[, ]/g, "");
  else if (/^-?\d+,\d+$/.test(t)) t = t.replace(",", ".");
  return /^-?(\d+\.?\d*|\.\d+)$/.test(t) ? Number(t) : NaN;
}

/** The largest unit that gives a whole number, else the largest that is not
 * more than the total, else the smallest. */
export function bestUnit(total: number, units: Unit[]): Unit {
  const down = [...units].reverse();
  return (
    down.find((u) => total >= u.size && total % u.size === 0) ?? down.find((u) => total >= u.size) ?? units[0]!
  );
}

export const unitName = (u: Unit, n: number): string => (n === 1 ? u.one : u.many);

export function sayQuantity(total: number, units: Unit[]): string {
  const u = bestUnit(total, units);
  const n = total / u.size;
  return `${showNumber(n)} ${unitName(u, n)}`;
}

const WORD = /(\d{1,3}(?:[, ]\d{3})+(?:\.\d+)?|\d+(?:[.,]\d+)?)\s*([a-z]+)/gi;

function unitOf(word: string, units: Unit[]): Unit | undefined {
  const w = word.toLowerCase();
  const short: Record<string, string> = { hr: "h", hrs: "h", min: "m", mins: "m", sec: "s", secs: "s", k: "KB", kib: "KB", m: "MB", mib: "MB", g: "GB", gib: "GB", t: "TB", tib: "TB" };
  return (
    units.find((u) => [u.id, u.one, u.many].some((n) => n.toLowerCase() === w)) ??
    units.find((u) => u.id === short[w])
  );
}

/** A quantity typed or pasted with its unit, such as 72h or 1.5 GB, in the base
 * unit. Null when it is anything else, a bare number among them. */
export function readQuantity(text: string, units: Unit[]): number | null {
  let total = 0;
  let found = false;
  let known = true;
  const rest = text.replace(WORD, (_all, n: string, word: string) => {
    const u = unitOf(word, units);
    if (!u) known = false;
    else total += parseNumber(n) * u.size;
    found = true;
    return "";
  });
  return found && known && rest.replace(/[,\s]/g, "") === "" ? total : null;
}

export interface Limits {
  min?: number;
  max?: number;
}

/** The limits in words, or "" when there are none. */
export function sayLimits({ min, max }: Limits, say: (n: number) => string): string {
  if (min !== undefined && max !== undefined) return `from ${say(min)} to ${say(max)}`;
  if (max !== undefined) return `up to ${say(max)}`;
  return min !== undefined ? `${say(min)} or more` : "";
}

export const outside = (n: number, { min, max }: Limits): boolean =>
  (min !== undefined && n < min) || (max !== undefined && n > max);
