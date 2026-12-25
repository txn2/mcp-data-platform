import { http, HttpResponse } from "msw";

import type { AspectName, Aspects } from "@/api/portal/catalog";
import type { CatalogRow, ItemChange } from "@/api/portal/hooks/catalogTables";
import { allDefinitions, aspectsOf, browse, columnOf, findTable, historyOf, mockCatalogConnections, readCatalogTable, schemaOf, searchDatasets, suggestions, tableRows, versionsOf, writeAspect, writes } from "../data/catalog";
import type { SeedTable } from "../data/catalogSeed";
import { mockList, type MockList } from "../serverList";
import { changedMeanwhile, takeBackOwn } from "./definitions";

// The tables of the data catalog (#3342, #3343, internal/httpserver/catalogapi).
const BASE = "/api/v1/portal/catalog";

const refused = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: detail, status, detail }, { status });
const notFound = () => refused(404, "dataset not found");
const readOnly = () => (writes() ? undefined : refused(403, "Your persona may not write to the catalog."));
const asked = (request: Request) => new URL(request.url).searchParams;
const refIn = (request: Request) => asked(request).get("ref") ?? "";

const by = (key: (r: CatalogRow) => string) => (a: CatalogRow, b: CatalogRow) => key(a).localeCompare(key(b), undefined, { numeric: true });
const nameOf = (reference: string) => allDefinitions().find((d) => d.reference === reference)?.name;
const orNone = (list: string[]) => (list.length ? list : [""]);

/** The rows, each with the columns that the words of the search are in. */
function withColumns(request: Request): CatalogRow[] {
  const words = (asked(request).get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return tableRows();
  return tableRows().map((row) => {
    const found = (findTable(row.reference)?.columns ?? []).filter((c) => words.some((w) => `${c.name} ${c.aspects.description ?? ""}`.toLowerCase().includes(w)));
    return found.length ? { ...row, found_columns: found.slice(0, 5).map((c) => ({ reference: columnOf(row.reference, c.name), name: c.name, description: c.aspects.description })), found_columns_total: found.length } : row;
  });
}

const TABLES: MockList<CatalogRow> = {
  text: (r) => [r.name, r.path, r.connection, r.description, ...r.tags, ...(r.found_columns ?? []).map((c) => `${c.name} ${c.description ?? ""}`)],
  times: { changed: (r) => historyOf(r.reference)[0]?.written_at },
  filters: {
    connection: (r) => [`${r.connection_kind}/${r.connection}`], tag: (r) => orNone(r.tags), domain: (r) => [r.domain ?? ""], owner: (r) => orNone(r.owners.map((o) => o.owner)),
    description: (r) => [r.description ? "written" : "nothing"], kind: (r) => [r.type], found: (r) => [r.removed_at ? "no" : "yes"],
  },
  sorts: { name: by((r) => r.name), where: by((r) => `${r.connection} ${r.path}`), domain: by((r) => r.domain_name ?? "~"), undescribed: (a, b) => a.columns - a.columns_described - (b.columns - b.columns_described), changed: by((r) => historyOf(r.reference)[0]?.written_at ?? "") },
  labels: { connection: (v) => v.split("/")[1] ?? v, domain: (v) => nameOf(v) ?? v },
};

const COLUMNS: MockList<SeedTable["columns"][number]> = { text: (c) => [c.name], id: (c) => c.name };

/** The entry of a part that an item is. */
function indexIn(list: unknown[], aspect: AspectName, item: unknown): number {
  const keyOf = (x: unknown) => {
    if (typeof x === "string") return x;
    const o = x as Record<string, string>;
    return aspect === "owners" ? `${o.owner} ${o.type ?? ""}` : (o.id ?? "");
  };
  return list.findIndex((x) => keyOf(x) === keyOf(item));
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const MEANWHILE = "It is another one by now. Look at it again.";

/** The facts after a change, or why it is refused. */
function changedFacts(facts: Record<string, string>, { action, item, was }: ItemChange): Record<string, string> | string {
  const { name, value } = item as { name: string; value: string };
  if (action === "add" && name in facts) return `"${name}" is there already. Change that one, or choose another name.`;
  if (was && facts[name] !== (was as { value: string }).value) return MEANWHILE;
  const { [name]: gone, ...rest } = facts;
  void gone;
  return action === "remove" ? rest : { ...facts, [name]: value };
}

function changedList(list: unknown[], change: ItemChange): unknown[] | string {
  const { action, item, aspect, was } = change;
  const at = indexIn(list, aspect, item);
  if (action === "add") return at >= 0 ? "It is there already." : [...list, item];
  if (at < 0 || (was && !same(list[at], was))) return MEANWHILE;
  return action === "remove" ? list.filter((_, i) => i !== at) : list.map((x, i) => (i === at ? item : x));
}

/** The part after one entry of it changed, or why it is refused. */
function changedPart(now: unknown, change: ItemChange): unknown {
  if (change.aspect === "domain") return change.action === "remove" ? null : change.item;
  if (change.aspect === "custom_properties") return changedFacts((now as Record<string, string> | undefined) ?? {}, change);
  return changedList((now as unknown[] | undefined) ?? [], change);
}

export const platformCatalogHandlers = [
  http.get(`${BASE}/connections`, () => HttpResponse.json({ connections: mockCatalogConnections, writable: writes() })),
  http.get(`${BASE}/datasets`, ({ request }) => {
    const q = asked(request);
    return HttpResponse.json({ results: searchDatasets({ q: q.get("q") ?? "", kind: q.get("connection_kind") ?? "", connection: q.get("connection") ?? "", tags: q.getAll("tag") }) });
  }),
  http.get(`${BASE}/browse`, ({ request }) => {
    const q = asked(request);
    return HttpResponse.json({ entries: browse(q.get("connection_kind") ?? "", q.get("connection") ?? "", q.get("path") ?? "") });
  }),
  http.get(`${BASE}/tables/list`, ({ request }) => mockList(request, withColumns(request), TABLES, { writable: writes() })),
  http.get(`${BASE}/dataset/columns/list`, ({ request }) => {
    const table = findTable(refIn(request));
    return table ? mockList(request, table.columns, COLUMNS) : notFound();
  }),
  http.get(`${BASE}/dataset`, ({ request }) => {
    const one = readCatalogTable(refIn(request));
    return one ? HttpResponse.json(one) : notFound();
  }),
  http.get(`${BASE}/schema-document`, ({ request }) => {
    const one = schemaOf(refIn(request));
    return one ? HttpResponse.json(one) : refused(404, "schema document not found");
  }),
  http.get(`${BASE}/history`, ({ request }) => HttpResponse.json({ changes: historyOf(refIn(request)) })),
  http.get(`${BASE}/suggestions`, ({ request }) => HttpResponse.json({ items: suggestions(asked(request).get("what") ?? "") })),
  http.post(`${BASE}/item`, async ({ request }) => {
    const change = (await request.json()) as ItemChange;
    const aspects = aspectsOf(change.reference) as Record<string, unknown> | undefined;
    if (!aspects) return readOnly() ?? notFound();
    const next = changedPart(aspects[change.aspect], change);
    if (typeof next === "string" && change.aspect !== "domain") return refused(409, next);
    writeAspect(change.reference, change.aspect, next);
    return HttpResponse.json({ value: next, versions: versionsOf(change.reference) });
  }),
  http.put(`${BASE}/aspect`, async ({ request }) => {
    const { reference, aspect, value } = (await request.json()) as { reference: string; aspect: AspectName; value: unknown };
    const no = readOnly() ?? changedMeanwhile(request.headers.get("If-Match")?.replace(/"/g, ""), versionsOf(reference)[aspect]);
    if (no) return no;
    const change = writeAspect(reference, aspect, value);
    return change ? HttpResponse.json(change) : notFound();
  }),
  http.put(`${BASE}/aspects`, async ({ request }) => {
    const { reference, aspects, versions = {} } = (await request.json()) as { reference: string; aspects: Aspects; versions?: Partial<Record<AspectName, string>> };
    const parts = Object.keys(aspects) as AspectName[];
    const now = versionsOf(reference);
    const no = readOnly() ?? parts.map((p) => changedMeanwhile(versions[p], now[p])).find(Boolean);
    if (no) return no;
    parts.filter((p) => !same(aspects[p] ?? undefined, aspectsOf(reference)?.[p])).forEach((p) => writeAspect(reference, p, aspects[p]));
    return HttpResponse.json({ versions: versionsOf(reference) });
  }),
  http.post(`${BASE}/put-back`, async ({ request }) => {
    const { reference, change_id: id, everything } = (await request.json()) as { reference: string; change_id: string; everything?: boolean };
    const no = readOnly();
    if (no) return no;
    if (!findTable(reference) && !aspectsOf(reference)) return takeBackOwn(reference, id, everything);
    const change = historyOf(reference).find((c) => c.id === id);
    if (!change) return refused(404, "change not found");
    writeAspect(reference, change.aspect, change.previous, id);
    return HttpResponse.json({ versions: versionsOf(reference) });
  }),
];
