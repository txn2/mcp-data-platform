// What a list page works out from its rows, its columns and its address (#3274).

import { sayDay } from "./chartTime";
import { plural, sayHour, sayShortDate } from "./values";

export type SortDir = "asc" | "desc";

/** What a column holds, which decides how its order is said and which way it starts. */
export type ListOrder = "text" | "time" | "amount" | "trouble";

const DIRECTIONS: Record<ListOrder, Record<SortDir, string>> = {
  text: { asc: "A to Z", desc: "Z to A" },
  time: { asc: "Oldest first", desc: "Newest first" },
  amount: { asc: "Smallest first", desc: "Largest first" },
  trouble: { asc: "Problems first", desc: "Problems last" },
};

export const sayDirection = (order: ListOrder, dir: SortDir): string => DIRECTIONS[order][dir];

/** Names start at A, and how something stands at the problems. Times and amounts start at the newest and the largest. */
export const startsAt = (order: ListOrder): SortDir => (order === "text" || order === "trouble" ? "asc" : "desc");

/** What a person chose for a list. All of it belongs in the address, so that a link gives the same list. */
export interface ListLook {
  q: string;
  /** The chosen values of each filter. */
  filters: Record<string, string[]>;
  /** null: the list's own order, or the best match first while searching. */
  sort: { key: string; dir: SortDir } | null;
  /** Columns shown, though they start hidden, and the other way round. */
  flipped: string[];
}

export interface ListState extends ListLook {
  /** From 1. */
  page: number;
  layout: "rows" | "pictures";
  /** The saved view it was opened with. */
  view: string | null;
}

export const EMPTY_LIST: ListState = { q: "", filters: {}, sort: null, flipped: [], page: 1, layout: "rows", view: null };

const inUse = (filters: ListLook["filters"]) => Object.entries(filters).filter(([, v]) => v.length > 0);

export const chosenFilters = (state: Pick<ListLook, "filters">): number => inUse(state.filters).length;

/** Whether the list shows only part of what there is. */
export const isNarrowed = (state: Pick<ListLook, "q" | "filters">): boolean => state.q.trim() !== "" || chosenFilters(state) > 0;

const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

const sameSort = (a: ListLook["sort"], b: ListLook["sort"]) => a?.key === b?.key && a?.dir === b?.dir;

/** Whether two looks show the same list, whatever the order things were chosen in. */
export function sameLook(a: ListLook, b: ListLook): boolean {
  const [had, has] = [inUse(a.filters), inUse(b.filters)];
  return a.q.trim() === b.q.trim() && sameSort(a.sort, b.sort) && sameSet(a.flipped, b.flipped)
    && had.length === has.length && had.every(([k, v]) => sameSet(v, b.filters[k] ?? []));
}

const FILTER = "f.";
const OWN_KEYS = ["q", "sort", "columns", "page", "layout", "view"];

const writeSort = (sort: ListLook["sort"]) => (sort ? `${sort.dir === "desc" ? "-" : ""}${sort.key}` : "");

/** The list as a query string. Everything else in the address is kept. */
export function toAddress(state: ListState, search = ""): string {
  const q = new URLSearchParams(search);
  for (const key of [...q.keys()]) if (key.startsWith(FILTER) || OWN_KEYS.includes(key)) q.delete(key);
  const put = (key: string, value: string) => { if (value) q.set(key, value); };
  put("q", state.q.trim());
  for (const [k, values] of inUse(state.filters)) for (const v of values) q.append(FILTER + k, v);
  put("sort", writeSort(state.sort));
  put("columns", state.flipped.join(","));
  // What it is without being said is left out, so that a plain list has a plain address.
  put("page", `${state.page}`.replace(/^1$/, ""));
  put("layout", state.layout.replace("rows", ""));
  put("view", state.view ?? "");
  const text = q.toString();
  return text ? `?${text}` : "";
}

const readSort = (text: string | null): ListLook["sort"] => (text ? { key: text.replace(/^-/, ""), dir: text.startsWith("-") ? "desc" : "asc" } : null);

const readPage = (text: string | null) => Math.max(1, Math.floor(Number(text)) || 1);

export function fromAddress(search: string): ListState {
  const q = new URLSearchParams(search);
  const filters: Record<string, string[]> = {};
  q.forEach((value, key) => {
    // The empty value of a filter stands for "not filled in".
    if (key.startsWith(FILTER)) (filters[key.slice(FILTER.length)] ??= []).push(value);
  });
  return {
    q: q.get("q") ?? "",
    filters,
    sort: readSort(q.get("sort")),
    flipped: (q.get("columns") ?? "").split(",").filter(Boolean),
    page: readPage(q.get("page")),
    layout: q.get("layout") === "pictures" ? "pictures" : "rows",
    view: q.get("view"),
  };
}

export type Nouns = readonly [one: string, many: string];

/** "138 assets", or "more than 10,000 assets" when the count stopped there. */
export const sayTotal = (n: number, [one, many]: Nouns, atLeast = false): string => `${atLeast ? "more than " : ""}${plural(n, one, many)}`;

/** The line under a list's title: how many there are, or how many of them match. */
export function sayFound({ total, all, atLeast, allAtLeast, narrowed, best }: {
  total: number;
  /** How many there are without the search and the filters, when that is known. */
  all?: number;
  atLeast?: boolean;
  allAtLeast?: boolean;
  narrowed: boolean;
  /** The best match is first. */
  best?: boolean;
}, nouns: Nouns): string {
  const found = `${atLeast ? "more than " : ""}${total.toLocaleString("en-US")}`;
  if (!narrowed || all === undefined) {
    const said = sayTotal(total, nouns, atLeast);
    return `${said[0]!.toUpperCase()}${said.slice(1)}${narrowed && best && total > 0 ? ", best matches first" : ""}`;
  }
  const said = `${found} of ${sayTotal(all, [nouns[1], nouns[1]], allAtLeast)}${best && total > 0 ? ", best matches first" : ""}`;
  return `${said[0]!.toUpperCase()}${said.slice(1)}`;
}

const ENDS = [9, 10, 8, 11, 7, 12, 6, 13, 5, 14];

/**
 * A long name is cut in its middle, since names that begin alike differ at the
 * end. Returns the part that may be cut and the end that never is, which
 * starts at a word where one is near.
 */
export function splitName(name: string): [start: string, end: string] {
  const letters = [...name];
  if (letters.length < 18) return [name, ""];
  const n = ENDS.find((k) => letters[letters.length - k - 1] === " ") ?? 9;
  return [letters.slice(0, -n).join(""), letters.slice(-n).join("")];
}

export interface FitColumn {
  id: string;
  width: number;
}

/**
 * Which columns there is room for. The ones a person just asked for come
 * first, then the one the list is ordered by, then the order they are listed
 * in. What is shown keeps the listed order.
 */
export function fitColumns<C extends FitColumn>(columns: C[], room: number, first: (string | undefined)[] = []): { shown: C[]; left: C[] } {
  const rank = (c: C) => { const i = first.indexOf(c.id); return i < 0 ? first.length : i; };
  const kept = new Set<string>();
  let used = 0;
  for (const c of [...columns].sort((a, b) => rank(a) - rank(b))) {
    if (used + c.width > room) continue;
    used += c.width;
    kept.add(c.id);
  }
  return { shown: columns.filter((c) => kept.has(c.id)), left: columns.filter((c) => !kept.has(c.id)) };
}

/** The columns that say the same thing on every row, which is said once above the list instead. */
export function alike<C, R>(columns: C[], rows: R[], textOf: (column: C, row: R) => string): C[] {
  if (rows.length < 2) return [];
  return columns.filter((c) => rows.every((r) => textOf(c, r) === textOf(c, rows[0]!)));
}

const LETTER = 7.4;
const WIDEST = 560;

/**
 * How wide each column is on a screen with room to spare. The names take what
 * they need, up to two fifths. Then columns whose text would be cut get more,
 * and the rest is shared.
 */
export function spreadColumns<C extends FitColumn & { number?: boolean }>(columns: C[], room: number, { nameLetters, nameMin, letters }: {
  nameLetters: number;
  nameMin: number;
  letters: (column: C) => number;
}): Record<string, number> {
  const widths: Record<string, number> = Object.fromEntries(columns.map((c) => [c.id, c.width]));
  const name = Math.min(room * 0.4, Math.max(nameMin, nameLetters * LETTER + 34));
  let spare = Math.floor(room - columns.reduce((sum, c) => sum + c.width, 0) - name);
  if (spare < 16) return widths;
  const short = columns.map((c) => ({ id: c.id, by: Math.min(WIDEST, letters(c) * LETTER + 40) - c.width })).filter((c) => c.by > 0);
  const share = Math.min(1, spare / (short.reduce((sum, c) => sum + c.by, 0) || 1));
  for (const { id, by } of short) {
    widths[id]! += Math.floor(by * share);
    spare -= Math.floor(by * share);
  }
  const wordy = columns.filter((c) => !c.number);
  const each = Math.floor(spare / (wordy.length + 1));
  for (const c of wordy) widths[c.id]! += each;
  return widths;
}

/** Ticks or unticks one row, or every row between it and the last one ticked. */
export function pick(ids: string[], chosen: ReadonlySet<string>, id: string, last?: string): Set<string> {
  const next = new Set(chosen);
  const on = !chosen.has(id);
  const [from, to] = [ids.indexOf(last ?? ""), ids.indexOf(id)];
  const run = from < 0 ? [id] : ids.slice(Math.min(from, to), Math.max(from, to) + 1);
  for (const one of run) {
    if (on) next.add(one);
    else next.delete(one);
  }
  return next;
}

/** Every row of the page, or none of them. The ones on other pages stay as they are. */
export function pickPage(ids: string[], chosen: ReadonlySet<string>): Set<string> {
  const all = ids.every((id) => chosen.has(id));
  const next = new Set(chosen);
  for (const id of ids) {
    if (all) next.delete(id);
    else next.add(id);
  }
  return next;
}

const DAYS = "..";

const MOMENT = /^\d{4}-\d\d-\d\dT[\d:.]+Z$/;

/** Two moments as one value of a filter: from the first until just before the second. A bar of a chart leads to its rows with it. */
export const writeMoments = (from: Date, until: Date): string => `${from.toISOString()}${DAYS}${until.toISOString()}`;

export function readMoments(value: string | undefined): { from: Date; until: Date } | null {
  const [from = "", until = ""] = value?.split(DAYS) ?? [];
  return MOMENT.test(from) && MOMENT.test(until) ? { from: new Date(from), until: new Date(until) } : null;
}

/** "Dec 24, 2:00 PM to 3:00 PM" */
function sayMoments({ from, until }: { from: Date; until: Date }): string {
  const [day, last] = [sayShortDate(from), sayShortDate(until)];
  return `${day}, ${sayHour(from)} to ${day === last || until.getHours() + until.getMinutes() === 0 ? "" : `${last}, `}${sayHour(until)}`;
}

/** A value that says a time by itself, and not by a name such as "7d". */
export const isTime = (value: string): boolean => readDays(value) !== null || readMoments(value) !== null;

/** Days a person chose, as one value of a filter. Turned round when the last one is before the first. */
export function readDays(value: string | undefined): { from: string; to: string } | null {
  if (!value?.includes(DAYS) || readMoments(value)) return null;
  const [from = "", to = ""] = value.split(DAYS);
  return from && to && from > to ? { from: to, to: from } : { from, to };
}

export const writeDays = (from: string, to: string): string[] => (from || to ? [`${from}${DAYS}${to}`] : []);

export function sayDays(value: string, today = `${new Date().getFullYear()}`): string {
  const moments = readMoments(value);
  if (moments) return sayMoments(moments);
  const days = readDays(value);
  if (!days) return value;
  const [from, to] = [days.from && sayDay(days.from, today), days.to && sayDay(days.to, today)];
  if (from && to) return from === to ? from : `${from} to ${to}`;
  return from ? `from ${from}` : `until ${to}`;
}

/** What a filter in use says: "Owner: Priya Shah or Sam Ortiz or 2 more". */
export function sayFilter(label: string, values: string[], nameOf: (value: string) => string = (v) => v): string {
  const said = values.slice(0, 2).map((v) => (isTime(v) ? sayDays(v) : nameOf(v))).join(" or ");
  return `${label}: ${said}${values.length > 2 ? ` or ${values.length - 2} more` : ""}`;
}
