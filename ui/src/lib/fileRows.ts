import { cellText, compareCells } from "@/components/renderers/cellText";
import { placesIn } from "@/lib/documentFind";
import { sayCount } from "@/lib/values";

// The rows of a table file: how a value is written, found and put in order.

export type Row = Record<string, unknown>;

/** Rows drawn at once. */
export const PAGE = 200;
/** A longer value is cut in the table, and read whole in the row's own window. */
export const CUT = 200;

/** Where a CSV line or a record held more values than there are columns. */
export const EXTRA = Symbol("extra values");

export const extraOf = (row: Row): unknown[] => (row as Record<symbol, unknown>)[EXTRA] as unknown[] | undefined ?? [];

const PLAIN = /^-?(0|[1-9]\d*)(\.\d+)?$/;
const WRITTEN = /^[-(]?\s*[$€£¥]?\s*\d[\d,]*(\.\d+)?\s*%?\)?$/;

/** A value as a number, or null. "007" is a code, not a number. */
export function numberIn(value: unknown): number | bigint | null {
  if (typeof value === "bigint") return value;
  if (typeof value === "number") return Number.isNaN(value) ? null : value;
  if (typeof value !== "string") return null;
  const text = value.trim();
  if (PLAIN.test(text)) return Number(text);
  if (!WRITTEN.test(text) || /^\(?-?0\d/.test(text)) return null;
  const n = Number(text.replace(/[^\d.]/g, ""));
  return /^[-(]/.test(text) ? -n : n;
}

const blank = (value: unknown) => value === null || value === undefined || value === "";

export interface ColumnKind {
  /** Every value is a number, so they stand to the right and are ordered by size. */
  numeric: boolean;
  /** Written with commas: an amount, not a number that is a name or a year. */
  grouped: boolean;
}

const NAMES_A_THING = /(^|[^a-z])(id|ids|year|code|zip|postcode|phone|number|no|key|sku)$/i;
const CAMEL_ID = /[a-z](Id|ID)$/;

const isYear = (n: number | bigint) => typeof n === "number" && Number.isInteger(n) && n >= 1800 && n <= 2200;

/** What a column holds. Looks at the first rows only: a file can have a million. */
export function columnKind(name: string, rows: Row[], look = 1000): ColumnKind {
  let seen = 0;
  let years = true;
  for (let i = 0; i < rows.length && i < look; i++) {
    const value = rows[i]![name];
    if (blank(value)) continue;
    const n = numberIn(value);
    if (n === null) return { numeric: false, grouped: false };
    seen++;
    years = years && isYear(n);
  }
  return { numeric: seen > 0, grouped: seen > 0 && !years && !NAMES_A_THING.test(name) && !CAMEL_ID.test(name) };
}

/** "41200.50" is 41,200.50. The digits after the point stay as they were written. */
function withCommas(text: string): string {
  const [whole, rest] = text.split(".") as [string, string?];
  const sign = whole.startsWith("-") ? "-" : "";
  const digits = whole.slice(sign.length).replace(/\B(?=(\d{3})+$)/g, ",");
  return `${sign}${digits}${rest === undefined ? "" : `.${rest}`}`;
}

/** A value as it is written in the table. */
export function shownText(value: unknown, kind: ColumnKind): string {
  const text = cellText(value);
  return kind.grouped && PLAIN.test(text) ? withCommas(text) : text;
}

const wordsOf = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** The rows that hold every word, each word anywhere in the row. */
export function findRows<T>(rows: T[], query: string, written: (row: T) => string): T[] {
  const words = wordsOf(query);
  if (words.length === 0) return rows;
  return rows.filter((row) => {
    const text = written(row);
    return words.every((w) => text.includes(w));
  });
}

/** All of a row as one text to look in, with each number as stored and as shown. */
export function rowText(row: Row, columns: string[], kinds: ColumnKind[]): string {
  return columns
    .map((c, i) => {
      const plain = cellText(row[c]);
      const shown = shownText(row[c], kinds[i]!);
      return shown === plain ? plain : `${plain} ${shown}`;
    })
    .join("\n")
    .toLowerCase();
}

/** Where the words stand in one text, without one place inside another. */
export function placesOfWords(text: string, query: string): { from: number; to: number }[] {
  const all = wordsOf(query).flatMap((w) => placesIn(text, w)).sort((a, b) => a.from - b.from || b.to - a.to);
  const out: { from: number; to: number }[] = [];
  for (const p of all) {
    const last = out[out.length - 1];
    if (last && p.from < last.to) last.to = Math.max(last.to, p.to);
    else out.push({ ...p });
  }
  return out;
}

export interface Order {
  column: string;
  down: boolean;
}

/** The next order when a heading is pressed: up, down, then as in the file. */
export function nextOrder(order: Order | null, column: string): Order | null {
  if (order?.column !== column) return { column, down: false };
  return order.down ? null : { column, down: true };
}

/** Values without anything in them come last, either way round. */
export function putInOrder<T>(items: T[], order: Order | null, numeric: boolean, rowOf: (item: T) => Row): T[] {
  if (!order) return items;
  const { column, down } = order;
  const value = (item: T) => {
    const v = rowOf(item)[column];
    return numeric ? numberIn(v) ?? v : v;
  };
  return [...items].sort((a, b) => {
    const x = value(a);
    const y = value(b);
    if (blank(x) || blank(y)) return Number(blank(x)) - Number(blank(y));
    return compareCells(x, y) * (down ? -1 : 1);
  });
}

/** "5, 7 and 12" */
export function listed(items: (string | number)[]): string {
  if (items.length < 2) return items.join("");
  return `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`;
}

const NAMED = 3;

/** "Row 5 has", "Rows 5 and 9 have", or "12 rows have" when there are too many to name. */
function which(rows: number[]): string {
  if (rows.length > NAMED) return `${sayCount(rows.length)} rows have`;
  return rows.length === 1 ? `Row ${sayCount(rows[0]!)} has` : `Rows ${listed(rows.map(sayCount))} have`;
}

/** What to say of lines that do not have as many values as there are columns. */
export function unevenRows(short: number[], long: { row: number; extra: number }[]): string {
  const few = short.length ? `${which(short)} too few values` : "";
  if (long.length === 0) return few && `${few}.`;
  const one = long.length === 1 && long[0]!.extra === 1;
  const many = `${which(long.map((l) => l.row))} ${one ? "one too many" : "too many"}`;
  const said = few ? `${few} and ${many.charAt(0).toLowerCase()}${many.slice(1)}` : `${many} values`;
  return `${said}. ${one ? "The extra value is" : "The extra values are"} shown when you open the row.`;
}
