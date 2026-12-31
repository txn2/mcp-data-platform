import { HttpResponse } from "msw";

import { findRows, type Owner } from "@/lib/listSearch";

// How the server answers a list of the portal (internal/listquery), for the
// mock data: q, f.<filter>, sort, page and per_page, with a number beside each
// value of a filter that counts what the value would show.

const HOUR = 3_600_000;

/** When "6h" or "30d" begins: hours go back from now, and days are today and those before it. */
function startOf(value: string): number | undefined {
  const [, count, unit] = /^(\d+)([hd])$/.exec(value) ?? [];
  if (!count) return undefined;
  if (unit === "h") return Date.now() - Number(count) * HOUR;
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1 - Number(count)).getTime();
}

export interface MockList<T> {
  /** What the search looks through. */
  text: (item: T) => (string | undefined)[];
  /** The people a thing is found by. */
  owners?: (item: T) => Owner[];
  filters?: Record<string, (item: T) => (string | undefined)[]>;
  /** Filters by time. */
  times?: Record<string, (item: T) => string | undefined>;
  sorts?: Record<string, (a: T, b: T) => number>;
  /** The order without one being chosen. Left out, the items keep theirs. */
  order?: (a: T, b: T) => number;
  /** The name a search is ranked by: exactly it, then one that starts with what was typed, then one that holds it. */
  named?: (item: T) => string;
  labels?: Record<string, (value: string) => string>;
  /** What the answer calls its rows, where that is not "items", and what the address calls one of them. */
  rows?: string;
  id?: (item: T) => string;
}

function holds(value: string, at: string | undefined): boolean {
  if (!at) return false;
  const t = new Date(at).getTime();
  const start = startOf(value);
  if (start !== undefined) return t >= start;
  const [from = "", to = ""] = value.split("..");
  // Exact times leave out the end; days hold all of the last one.
  if (from.includes("T")) return t >= Date.parse(from) && t < Date.parse(to);
  return (!from || t >= new Date(`${from}T00:00:00`).getTime()) && (!to || t < new Date(`${to}T00:00:00`).getTime() + 24 * HOUR);
}

const namesOf = <T,>(list: MockList<T>) => [...Object.keys(list.filters ?? {}), ...Object.keys(list.times ?? {})];

/** The items that match, in the order asked for. */
function find<T>(asked: URLSearchParams, items: T[], list: MockList<T>) {
  const names = namesOf(list);
  const chosen = new Map(names.map((n) => [n, asked.getAll(`f.${n}`)]));
  const has = (item: T, name: string, value: string) =>
    list.times?.[name] ? holds(value, list.times[name](item)) : (list.filters?.[name]?.(item) ?? []).some((v) => (v ?? "") === value);
  const typed = asked.get("q") ?? "";
  const by = (item: T) => ({ names: list.named ? [list.named(item)] : [], text: list.text(item), owners: list.owners?.(item) });
  const searched = findRows(items, typed, by, false);
  const matching = (without?: string) =>
    searched.filter((item) => {
      return names.every((n) => n === without || !chosen.get(n)?.length || chosen.get(n)?.some((v) => has(item, n, v)));
    });
  const found = matching();
  const sort = asked.get("sort") ?? "";
  const order = list.sorts?.[sort.replace(/^-/, "")] ?? list.order;
  if (order) found.sort(sort.startsWith("-") ? (a, b) => order(b, a) : order);
  return { found: list.named && !sort ? findRows(found, typed, by) : found, matching, chosen, has };
}

/** What the list does not have is refused, as by the server. */
function refusal<T>(asked: URLSearchParams, list: MockList<T>) {
  const sort = asked.get("sort")?.replace(/^-/, "");
  const filter = [...asked.keys()].find((k) => k.startsWith("f.") && !namesOf(list).includes(k.slice(2)));
  if (!filter && (!sort || list.sorts?.[sort])) return undefined;
  const detail = filter ? `there is no filter ${filter.slice(2)}` : `the list cannot be in the order of ${sort}`;
  return HttpResponse.json({ type: "about:blank", title: "Bad Request", status: 400, detail }, { status: 400 });
}

/** What a search by words finds: everything that holds each of them. */
export function mockFound<T>(request: Request, items: T[], text: MockList<T>["text"]): T[] {
  const params = new URL(request.url).searchParams;
  const words = (params.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
  return items.filter((item) => words.every((w) => text(item).join(" ").toLowerCase().includes(w))).slice(0, Number(params.get("limit") ?? 20));
}

/** Answers a list request from items, which are what the signed-in person can see. `more` goes beside them. */
export function mockList<T>(request: Request, items: T[], list: MockList<T>, more: object = {}) {
  const asked = new URL(request.url).searchParams;
  const refused = refusal(asked, list);
  if (refused) return refused;
  const { found, matching, chosen, has } = find(asked, items, list);
  const filters = Object.fromEntries(
    namesOf(list).map((name) => {
      const others = matching(name);
      const offered = list.times?.[name] ? ["1h", "24h", "7d"] : others.flatMap((item) => (list.filters?.[name]?.(item) ?? []).map((v) => v ?? ""));
      const values = [...new Set([...offered, ...(chosen.get(name) ?? [])])];
      const counted = values.map((value) => ({ value, label: list.labels?.[name]?.(value), count: others.filter((item) => has(item, name, value)).length }));
      return [name, list.times?.[name] ? counted : counted.sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))];
    }),
  );
  const page = Number(asked.get("page") ?? 1);
  const perPage = Number(asked.get("per_page") ?? 50);
  if (asked.get("only") === "rows") return HttpResponse.json({ ...rowsAlone(found, page, perPage), ...more });
  return HttpResponse.json({ [list.rows ?? "items"]: found.slice((page - 1) * perPage, page * perPage), total: found.length, all: items.length, filters, page, per_page: perPage, ...more });
}

/** The rows without the numbers beside the filters: how many there are is told as far as the page. */
export function rowsAlone<T>(found: T[], page: number, perPage: number) {
  const items = found.slice((page - 1) * perPage, page * perPage);
  const capped = found.length > page * perPage;
  return { items, total: (page - 1) * perPage + items.length + (capped ? 1 : 0), all: 0, filters: {}, page, per_page: perPage, ...(capped && { capped }) };
}

/** Where one item stands in the list that was asked for, and the ones beside it. */
export function mockPlace<T extends object>(request: Request, items: T[], list: MockList<T>, id: string) {
  const { found } = find(new URL(request.url).searchParams, items, list);
  const idOf = list.id ?? ((item: T) => String((item as { id: string | number }).id));
  const at = found.findIndex((item) => idOf(item) === id);
  const idAt = (i: number) => (at >= 0 && found[i] ? idOf(found[i]) : undefined);
  return { previous: idAt(at - 1), next: idAt(at + 1), position: at + 1, total: found.length };
}
