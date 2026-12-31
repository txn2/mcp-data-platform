import { useEffect, useRef } from "react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";

import type { FilterChoice } from "@/components/ui/list-filters";
import type { Neighbors } from "@/components/ui/list-sheet";
import { toAddress, type ListState } from "@/lib/list";
import { findRows, type Findable } from "@/lib/listSearch";
import { useDebounced } from "@/lib/useDebounced";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch as adminFetch, apiFetchAt } from "./admin/client";
import { apiFetch as portalFetch } from "./portal/client";
import { useNames } from "./portal/hooks/names";

// How a page reads a list the server searches, filters, orders, counts and
// cuts into pages (#3584, internal/listquery). The address of the page and the
// question to the server are the same text.

export interface FilterValue {
  value: string;
  label?: string;
  count: number;
}

export interface ServerList<R> {
  items: R[];
  /** How many match, and how many there are in all. */
  total: number;
  all: number;
  /** The values of each filter, with how many rows each would leave. */
  filters: Record<string, FilterValue[]>;
  page: number;
  per_page: number;
  /** More match than `total` says: the count stopped there. */
  capped?: boolean;
}

/** What the server is asked. The parts of the address only the page reads are left out. */
export function listQuery(state: ListState, perPage?: number): string {
  const q = new URLSearchParams(toAddress({ ...state, flipped: [], layout: "rows", view: null }));
  if (perPage) q.set("per_page", String(perPage));
  // The days of a filter, and those its choices are counted by, are the reader's days.
  q.set("tz", Intl.DateTimeFormat().resolvedOptions().timeZone);
  return q.toString();
}

interface Options<R, X = object> {
  /** What the list is kept under: a change to one of its items makes this out of date. */
  queryKey: readonly unknown[];
  /** "/assets/list". Its own parameters may stand in it. */
  path: string;
  /** Where the answer has its rows under a name of its own, such as "keys", and what the address calls one of them. */
  rows?: { in: string; id: (row: R) => string };
  state: ListState;
  admin?: boolean;
  /** Where its routes start, when that is neither the portal's nor the administrators': "/api/v1". */
  base?: string;
  perPage?: number;
  enabled?: boolean;
  /** Asks again after this many milliseconds, or as the answer says. */
  refetchInterval?: number | false | ((answer: (ServerList<R> & X) | undefined) => number | false);
  /** The filters whose values are people. Their choices are given names. */
  people?: string[];
  /** Rows arrive while the page is open. They are counted, and wait until the reader asks for them. */
  grows?: boolean;
  /**
   * What a row is found by, in the words of the server's own list. While all rows
   * fit in one answer, the page shows what a search finds as it is typed, and the
   * server's answer takes its place (#3734).
   */
  found?: (row: R) => Findable;
  /**
   * The list is long enough that counting it takes a while. The rows are asked
   * for by themselves and shown at once; the counts follow, and stay as they
   * are from page to page. The server has to know `only`.
   */
  countsApart?: boolean;
}

const joined = (path: string, query: string) => (query ? `${path}${path.includes("?") ? "&" : "?"}${query}` : path);

const TIMES: Record<string, string> = { "1h": "Last hour", "6h": "Last 6 hours", "24h": "Last 24 hours", "7d": "Last 7 days", "30d": "Last 30 days", "90d": "Last 90 days" };
const NOBODY = "Unknown";
const LOOKS_AGAIN = 60_000;

/** The rows of every list are its `items`, each with the `id` that opens it. */
const asItems = <R, A extends ServerList<R>>(answer: A, { in: key, id }: NonNullable<Options<R>["rows"]>): A =>
  ({ ...answer, items: ((answer as unknown as Record<string, R[]>)[key] ?? []).map((row) => ({ ...row, id: id(row) })) });

const statusOf = (error: unknown) => (error as { status?: number } | null)?.status;

/** What the server says when the list would take too long to read, which is no mistake in the address. */
function tooMuchOf(error: unknown): string | undefined {
  const body = (error as { body?: { type?: string; detail?: string } } | null)?.body;
  return body?.type === "urn:mcp-data-platform:problem:too-much-to-read" ? body.detail : undefined;
}

interface Asked<R> {
  queryKey: readonly unknown[];
  path: string;
  state: ListState;
  ask: (query: string) => Promise<ServerList<R>>;
  data?: ServerList<R>;
}

/** How many rows were added since the list was read, looked up once a minute. */
function useArrived<R>(on: boolean, { queryKey, path, state, ask, data }: Asked<R>): number {
  const newest = listQuery({ ...state, page: 1 }, 1);
  const now = useQuery({
    queryKey: [...queryKey, path, "count", newest],
    queryFn: () => ask(newest),
    enabled: on,
    // The list has just been counted, so the first look is a minute later.
    initialData: on ? data : undefined,
    staleTime: LOOKS_AGAIN,
    refetchInterval: LOOKS_AGAIN,
  });
  return on && data && now.data ? Math.max(0, now.data.total - data.total) : 0;
}

/** The choices of each filter, and the names of the people in them. */
function useChoices(filters: ServerList<unknown>["filters"] = {}, people: string[], chosen: ListState["filters"]) {
  const names = useNames(people.flatMap((f) => (filters[f] ?? []).map((v) => v.value)));
  const nameOf = (email?: string) => (email ? (names[email.toLowerCase()] ?? email) : NOBODY);
  const labelOf = (filter: string, { value, label }: FilterValue) => {
    if (people.includes(filter)) return nameOf(value);
    return label ?? TIMES[value] ?? (value === "" ? "None" : undefined);
  };
  return {
    /** The choices of one filter, named where the page knows better words than the server. */
    choices: (filter: string, name?: (value: string) => string | undefined): FilterChoice[] => {
      const offered = filters[filter] ?? [];
      // A link can ask for a time that the server does not offer.
      const linked = (chosen[filter] ?? []).filter((v) => TIMES[v] && !offered.some((o) => o.value === v)).map((v) => ({ value: v, label: TIMES[v]! }));
      return [...offered.map((v) => ({ value: v.value, label: name?.(v.value) ?? labelOf(filter, v), count: v.count })), ...linked];
    },
    /** The name of a person in one of the `people` filters, or the address. The server leaves out who is not known. */
    nameOf,
  };
}

interface Counting<A> {
  apart?: boolean;
  queryKey: readonly unknown[];
  query: string;
  ask: (query: string) => Promise<A>;
  enabled: boolean;
  grows: boolean;
}

/** The counts of a list, where they are asked for by themselves. Else they are in its answer. */
function useCounts<A extends ServerList<unknown>>(answer: A | undefined, { apart = false, queryKey, query, ask, enabled, grows }: Counting<A>) {
  const counts = useQuery({
    queryKey: [...queryKey, "counts", query],
    queryFn: () => ask(`${query}&only=counts`),
    placeholderData: keepPreviousData,
    enabled: enabled && apart,
    refetchOnWindowFocus: !grows,
  });
  if (!apart) return { said: answer, filters: answer?.filters, again: () => undefined };
  // The counts of another question are not those of the rows on the page.
  return { said: counts.isPlaceholderData ? undefined : counts.data, filters: counts.data?.filters, again: () => void counts.refetch() };
}

/**
 * The rows of a list page and what `ListPage` needs to know about them: give
 * it the whole answer, `<ListPage {...list} />`.
 */
export function useServerList<R, X = object>({ queryKey, path, rows, state, admin, base, perPage, enabled = true, refetchInterval, people = [], grows = false, countsApart, found }: Options<R, X>) {
  const typed = useDebounced(state.q, 250);
  const asked = { ...state, q: typed };
  const query = listQuery(asked, perPage);
  const ask = async (text: string) => {
    const answer = await (base ? apiFetchAt<ServerList<R> & X>(base, joined(path, text)) : (admin ? adminFetch : portalFetch)<ServerList<R> & X>(joined(path, text)));
    return rows ? asItems<R, typeof answer>(answer, rows) : answer;
  };
  const whole = useWhole<R>({ queryKey, path, state: asked, found });
  const read = useQuery({
    queryKey: [...queryKey, path, query],
    queryFn: () => ask(countsApart ? `${query}&only=rows` : query).then(whole.keep),
    placeholderData: keepPreviousData,
    enabled,
    refetchInterval: typeof refetchInterval === "function" ? (q) => refetchInterval(q.state.data) : refetchInterval,
    // Rows that arrived must not move the ones being read.
    refetchOnWindowFocus: !grows,
  });
  // The same on every page and in every order.
  const counted = listQuery({ ...asked, page: 1, sort: null }, perPage);
  const { data } = read;
  const counts = useCounts(data, { apart: countsApart, queryKey: [...queryKey, path], query: counted, ask, enabled, grows });
  const behind = read.isPlaceholderData || typed !== state.q;
  // The first rows go before all of them.
  const here = useHere<R>({ ...whole, ask: () => ask(whole.query), ready: data !== undefined, behind, found, state, perPage });
  const waiting = behind && !here;
  const arrived = useArrived<R>(grows && !waiting && data !== undefined, { queryKey, path, state: asked, ask, data });
  return {
    ...rowsOf(data, counts.said),
    ...here,
    load: howItLoads(data !== undefined, read.error, waiting),
    tooMuch: tooMuchOf(read.error),
    pageFailed: read.isError && data !== undefined,
    onAgain: () => {
      void read.refetch();
      counts.again();
    },
    fresh: { count: arrived, onShow: () => void read.refetch() },
    ...useChoices(counts.filters, people, state.filters),
    query: read,
  };
}

const WHOLE = 200;
/** How long all rows are good for a search. The server's answer follows each. */
const WHOLE_FOR = 60_000;

/** The question for all rows of a list, whatever is searched for. */
function useWhole<R>({ queryKey: list, path, state, found }: Pick<Options<R>, "queryKey" | "path" | "state" | "found">) {
  const qc = useQueryClient();
  const query = listQuery({ ...state, q: "", page: 1 }, WHOLE);
  const queryKey = [...list, path, "whole", query];
  return {
    query,
    queryKey,
    /** An answer without a search that holds every row saves asking for them. */
    keep: <A extends ServerList<R>>(answer: A): A => {
      if (found && !state.q.trim() && holdsAll(answer)) qc.setQueryData(queryKey, answer);
      return answer;
    },
  };
}

const holdsAll = (answer?: ServerList<unknown>) => answer !== undefined && answer.total <= answer.items.length;

interface Whole<R> extends Pick<Options<R>, "queryKey" | "state" | "found" | "perPage"> {
  ask: () => Promise<ServerList<R>>;
  /** The first rows are on the page. */
  ready: boolean;
  /** The server has not answered what is typed. */
  behind: boolean;
}

/** What the server is about to answer, found among all rows of the list. Nothing where they do not fit in one answer. */
function useHere<R>({ queryKey, ask, ready, behind, found, state, perPage = 50 }: Whole<R>) {
  const { data } = useQuery({ queryKey, queryFn: ask, enabled: ready && found !== undefined, staleTime: WHOLE_FOR });
  const rows = holdsAll(data) ? data?.items : undefined;
  const names = useNames(rows && found ? rows.flatMap((row) => found(row).owners ?? []).map((o) => o.address) : []);
  if (!found || !rows || !behind) return undefined;
  const by = (row: R): Findable => {
    const { owners, ...rest } = found(row);
    return { ...rest, owners: owners?.map((o) => ({ ...o, name: o.name ?? names[o.address?.toLowerCase() ?? ""] })) };
  };
  const held = findRows(rows, state.q, by, state.sort === null);
  return { rows: held.slice((state.page - 1) * perPage, state.page * perPage), total: held.length };
}

/** Until there are counts, a list has as many as its rows say, and how many there are in all is not known. */
function rowsOf<R>(data?: ServerList<R>, said?: Pick<ServerList<R>, "total" | "all" | "capped">) {
  if (!data) return { rows: [] as R[], total: 0 };
  const { total, capped: atLeast } = said ?? data;
  return { rows: data.items, total, atLeast, all: said?.all, perPage: data.per_page };
}

function howItLoads(there: boolean, error: unknown, waiting: boolean): "loading" | "failed" | "refused" | "searching" | undefined {
  if (statusOf(error) === 400) return "refused";
  if (!there) return error ? "failed" : "loading";
  return waiting && !error ? "searching" : undefined;
}

/** Where a row stands in its list, as the server answers with one row. */
export interface ListPlace {
  previous?: string;
  next?: string;
  /** From 1. 0 when the list does not hold it. */
  position: number;
  total: number;
}

interface ItemOptions<R> {
  /** The same as the list's, so that a change makes both out of date. */
  queryKey: readonly unknown[];
  /** "/assets", before the id. */
  path: string;
  /** "/page", after it, where that is a route of its own. */
  under?: string;
  admin?: boolean;
  state: ListState;
  open: OpenRow;
  /** The answer of `useServerList`. */
  list: { rows: R[]; total: number; perPage?: number; load?: string };
}

/** The page of a list that a position, from 1, stands on. */
export const pageOf = (position: number, perPage = 50) => Math.max(1, Math.ceil(position / perPage));

/** The place among the rows on the page, which is known before the server answers. */
function placeHere<R extends { id: string | number }>(id: string | null, { rows, total, perPage = 50, load }: ItemOptions<R>["list"], page: number): ListPlace | undefined {
  const i = load ? -1 : rows.findIndex((r) => String(r.id) === id);
  if (i < 0) return undefined;
  const idAt = (n: number) => (rows[n] ? String(rows[n].id) : undefined);
  return { previous: idAt(i - 1), next: idAt(i + 1), position: (page - 1) * perPage + i + 1, total };
}

/** Where the open row stands, and the way on. The page of the list knows it before the server does. */
export function useSteps<R extends { id: string | number }>({ open, list, state }: Pick<ItemOptions<R>, "open" | "list" | "state">, told?: ListPlace): Neighbors | undefined {
  const { id } = open;
  // Where a step led, until the list or the server says it.
  const led = useRef<ListPlace & { id: string }>(undefined);
  // A step past the last row of a page, asked for before the server has said what comes next.
  const asked = useRef<{ id: string | null; by: 1 | -1 }>(undefined);
  const guess = !told && led.current?.id === id ? led.current : undefined;
  const here = placeHere(id, list, state.page) ?? guess;
  const { position, total } = here ?? told ?? { position: 0, total: 0 };
  const step = (by: 1 | -1) => {
    const way = by === 1 ? "next" : "previous";
    const to = here?.[way] ?? told?.[way];
    asked.current = to || told ? undefined : { id, by };
    if (!to) return;
    led.current = { id: to, position: position + by, total };
    open.onStep(to, { page: pageOf(position + by, list.perPage) });
  };
  useEffect(() => {
    const wish = asked.current;
    if (!told || !wish) return;
    asked.current = undefined;
    if (wish.id === id) step(wish.by);
  });
  return position === 0 ? undefined : { at: position - 1, total, onStep: step };
}

/**
 * The row that is open beside a list, whole, and the way to the ones before
 * and after it. `ListSheet` takes the whole answer.
 */
export function useListItem<T extends { place: ListPlace }, R extends { id: string | number }>(options: ItemOptions<R>) {
  const { queryKey, path, under = "", admin, state, open } = options;
  const query = listQuery({ ...state, page: 1 });
  const read = useQuery({
    queryKey: [...queryKey, path, "one", open.id, query],
    queryFn: () => (admin ? adminFetch : portalFetch)<T>(joined(`${path}/${encodeURIComponent(open.id!)}${under}`, query)),
    enabled: open.id !== null,
  });
  return {
    item: read.data,
    load: itemLoad(read.data !== undefined, read.error),
    onAgain: () => void read.refetch(),
    steps: useSteps(options, read.data?.place),
    onClose: open.onClose,
  };
}

function itemLoad(there: boolean, error: unknown): "loading" | "failed" | "gone" | undefined {
  if (there) return undefined;
  if (!error) return "loading";
  return statusOf(error) === 404 ? "gone" : "failed";
}
