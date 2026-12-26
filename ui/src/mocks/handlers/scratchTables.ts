import { http, HttpResponse } from "msw";

import type { Removal, Outcome } from "@/api/tables/reconcile";
import type { ScratchDetail, ScratchRow, TableChange } from "@/api/tables/scratch";
import { compareNames } from "@/lib/sortByName";
import { MOCK_ME as ME, mockFullName, mockPersonOf } from "../data/accessPeople";
import { MOCK_NO_USES, mockQueryOf, mockRowsOf, mockScratch as store, type MockTable } from "../data/scratchStore";
import { mockList, type MockList } from "../serverList";
import { problem, stale } from "./answers";

// Scratch tables (#3430 to #3432), as internal/httpserver/tablepage and
// internal/admin/tablesapi answer them.

const BASE = "/api/v1/tables";
const RECONCILE = "/api/v1/admin/tables/reconcile";

const isAdmin = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const nameOf = (email: string) => { const p = mockPersonOf(email); return (p && mockFullName(p)) || email; };
const mayChange = (t: MockTable) => t.source.kind !== "webhook" && (isAdmin() || t.made_by === ME);
const find = (id: unknown) => store.tables.find((t) => t.id === id);
const notThere = () => problem(404, "Table not found. It may have been removed, or you do not have access to its connection.");
const REPAIR = "urn:mcp-data-platform:problem:csv-needs-repair";
const TORN = "3 rows have a line break inside a value (in the column “store”).";

/** The one asset among them is a colleague's, and not shared. */
const sourceOf = ({ source }: MockTable) => ({ ...source, may_open: !source.missing && (isAdmin() || source.kind === "resource") });

const rowOf = ({ id, name, full_name, connection, source, state, version, newest_version, follows, percent, reason, may_correct, columns, made_by, made_at, ...t }: MockTable): ScratchRow =>
  ({ id, name, full_name, connection, source: sourceOf({ ...t, source } as MockTable), state, version, newest_version, follows, percent, reason, may_correct, columns, made_by, made_at, may_change: mayChange({ ...t, source, made_by } as MockTable) });

const detailOf = ({ first: _first, total: _total, ...t }: MockTable): ScratchDetail => ({ ...t, source: sourceOf(t as MockTable), may_change: mayChange(t as MockTable), sql: mockQueryOf(t as MockTable) });

const STATES: Record<string, string> = { ok: "Newest version", live: "Live", pinned: "Fixed version", older: "Outdated", stuck: "Update failed", making: "Being made", updating: "Being updated", failed: "Creation failed", file_gone: "Source file deleted" };
const by = (of: (r: ScratchRow) => string) => (a: ScratchRow, b: ScratchRow) => compareNames(of(a), of(b));

const LIST: MockList<ScratchRow> = {
  text: (r) => [r.name, r.source.name, nameOf(r.made_by), r.made_by],
  filters: { state: (r) => [r.state], from: (r) => [r.source.kind], connection: (r) => [r.connection], made_by: (r) => [r.made_by] },
  sorts: {
    name: by((r) => r.name), file: by((r) => r.source.name), state: by((r) => STATES[r.state]!), connection: by((r) => r.connection), columns: (a, b) => a.columns - b.columns,
    made_by: by((r) => nameOf(r.made_by)), made: (a, b) => new Date(a.made_at).getTime() - new Date(b.made_at).getTime(),
  },
  order: (a, b) => new Date(b.made_at).getTime() - new Date(a.made_at).getTime(),
};

/** Answers a change with the table as it is then, or says why it did not happen. */
async function onTable(id: unknown, request: Request, change: (t: MockTable) => Promise<Response | void> | Response | void) {
  const t = find(id);
  if (!t) return notThere();
  if (!mayChange(t)) return problem(403, "Only the person who created this table and administrators can edit it.");
  const refused = stale(request, t.base_version, "marcus.johnson@example.com") ?? (await change(t));
  if (refused) return refused;
  t.base_version = String(Number(t.base_version) + 1);
  return HttpResponse.json(detailOf(t));
}

const bring = (t: MockTable) => Object.assign(t, { version: t.newest_version, state: t.follows ? "ok" : "pinned", reason: undefined, may_correct: false, percent: undefined });

function change(t: MockTable, { follows, corrects_file, header_line, columns }: TableChange) {
  const wrong = columns?.find((c, i) => c.type !== "VARCHAR" && c.type !== "DOUBLE" && t.first.some((r) => r[i] && !(c.type === "DATE" ? /^\d{4}-\d\d-\d\d$/ : /^\d+$/).test(r[i])));
  if (wrong) return problem(409, `Line 2: “${t.first[0]?.[columns!.indexOf(wrong)] ?? ""}” does not fit the type of this column. The table keeps its old columns.`, { line: 2, column: wrong.name });
  if (columns) Object.assign(t, { declared_columns: columns, columns: columns.length, own_columns: true, copy_reason: columns.some((c) => c.type !== "VARCHAR") ? "its columns have types" : undefined });
  if (header_line !== undefined) t.header_line = header_line;
  if (corrects_file !== undefined) t.corrects_file = corrects_file;
  if (follows !== undefined) {
    t.follows = follows;
    if (t.state !== "stuck") bring(t);
  }
  return undefined;
}

function update(t: MockTable, correct: boolean) {
  if (t.may_correct && !correct) return problem(409, TORN, { type: REPAIR });
  if (t.state === "failed") return void Object.assign(t, { state: "making", percent: 1, reason: undefined });
  if (correct) Object.assign(t, { newest_version: t.newest_version + 1, corrects_file: true });
  bring(t);
  if (t.all_text) Object.assign(t, { all_text: false, declared_columns: t.declared_columns.map((c) => (c.name.endsWith("_id") ? { ...c, type: "BIGINT" } : c)) });
  return undefined;
}

const LINES = [["store", "district", "opened", "sales"], ["Harbor Street", "North", "2019-04-01", "48200.50"], ["Old Town", "South", "2021-09-15", "39950.00"], ["Lake View", "North", "2016-02-20", "51000.00"]];

/** Makes a table from a file of the picker. The files of other pages are answered by their own handlers. */
async function make(id: unknown, request: Request) {
  const file = store.files.find((f) => f.id === id);
  if (!file) return undefined;
  const wanted = (await request.json()) as { connection: string; table_name?: string; repair?: boolean; follow?: boolean };
  if (id === "res-torn" && !wanted.repair) return problem(409, `${TORN} The file cannot be read as a table.`, { type: REPAIR });
  const name = `analyst_${(wanted.table_name ?? "table_1").replace(/^analyst_/, "")}`;
  const made: MockTable = { ...find("reg_2f1c8a") ?? store.tables[0]!, id: `reg_${name}`, name, full_name: `scratch.uploads.${name}`, connection: wanted.connection, source: { kind: file.kind, id: file.id, name: file.name, missing: false, may_open: true }, state: wanted.follow === false ? "pinned" : "ok", version: 1, newest_version: 1, follows: wanted.follow !== false, made_by: ME, made_at: new Date().toISOString(), base_version: "1", used_by: MOCK_NO_USES, description: undefined };
  store.tables = [made, ...store.tables.filter((t) => t.id !== made.id)];
  return HttpResponse.json({ id: made.id, table: made.name, query_table: made.full_name, columns: made.declared_columns, state: undefined }, { status: 201 });
}

const removed = (it: Removal): Outcome => {
  const found = Object.values(store.found);
  if (it.action === "drop") {
    found.forEach((f) => { f.orphans = f.orphans.filter((o) => o.table !== it.table); });
    return { ...it, done: true };
  }
  const entry = found.flatMap((f) => f.missing).find((m) => m.registration.id === it.registration_id);
  found.forEach((f) => { f.missing = f.missing.filter((m) => m !== entry); });
  return { ...it, table: entry?.registration.table, done: true };
};

const onlyAdministrators = () => (isAdmin() ? undefined : problem(403, "Only administrators can do this."));

export const scratchTableHandlers = [
  http.get(`${BASE}/list`, ({ request }) => mockList(request, store.tables.map(rowOf), LIST)),
  http.get(`${BASE}/connections`, () => HttpResponse.json({ connections: [{ name: "Reports", catalog: "reports", schema: "uploads" }, { name: "Salesforce", reason: "Scratch tables are not supported" }, { name: "Warehouse", catalog: "scratch", schema: "uploads" }] })),
  http.get(`${BASE}/name-available`, ({ request }) => {
    const name = `analyst_${(new URL(request.url).searchParams.get("name") ?? "").replace(/^analyst_/, "")}`;
    const taken = store.tables.find((t) => t.name === name);
    if (taken && taken.made_by !== ME) return HttpResponse.json({ available: false, reason: `${nameOf(taken.made_by)} has a table with this name. Choose another one.` });
    return HttpResponse.json({ available: true, full_name: `scratch.uploads.${name}`, replaces: taken?.id });
  }),
  http.get(`${BASE}/files`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    return HttpResponse.json({ items: store.files.filter((f) => f.name.toLowerCase().includes(q)), more: false });
  }),
  http.get(`${BASE}/files/:kind/:id/preview`, ({ params }) => {
    const format = store.files.find((f) => f.id === params.id)?.format ?? "csv";
    return HttpResponse.json(format === "csv" ? { format, records: LINES } : { format });
  }),
  http.get(`${BASE}/:id/detail`, ({ params }) => { const t = find(params.id); return t ? HttpResponse.json(detailOf(t)) : notThere(); }),
  http.get(`${BASE}/:id/rows`, ({ params }) => { const t = find(params.id); return t ? HttpResponse.json(mockRowsOf(t)) : notThere(); }),
  http.post(`${BASE}/:id/update`, async ({ params, request }) => {
    const { correct_file = false } = (await request.json()) as { correct_file?: boolean };
    const elsewhere = Object.values(store.found).find((f) => f.drifted.some((d) => d.registration.id === params.id));
    if (elsewhere) elsewhere.drifted = elsewhere.drifted.filter((d) => d.registration.id !== params.id);
    return onTable(params.id, request, (t) => update(t, correct_file));
  }),
  http.patch(`${BASE}/:id`, async ({ params, request }) => { const wanted = (await request.json()) as TableChange; return onTable(params.id, request, (t) => change(t, wanted)); }),
  http.delete(`${BASE}/:id`, ({ params, request }) => onTable(params.id, request, (t) => { store.tables = store.tables.filter((x) => x !== t); return HttpResponse.json({ id: t.id, left: false }); })),
  http.post("/api/v1/resources/:id/tables", ({ params, request }) => make(params.id, request)),
  http.post("/api/v1/portal/assets/:id/tables", ({ params, request }) => make(params.id, request)),

  http.get(`${RECONCILE}/connections`, () => onlyAdministrators() ?? HttpResponse.json({
    connections: Object.values(store.found).map((f) => ({ name: f.connection, leftover: f.orphans.length, missing: f.missing.length, elsewhere: f.drifted.length, findings: f.orphans.length + f.missing.length + f.drifted.length, failed: false })),
  })),
  http.get(RECONCILE, ({ request }) => {
    const asked = store.found[new URL(request.url).searchParams.get("connection") ?? ""];
    return onlyAdministrators() ?? (asked ? HttpResponse.json(asked) : problem(404, "This connection was not found."));
  }),
  http.post(RECONCILE, async ({ request }) => {
    const { repair } = (await request.json()) as { repair: Removal[] };
    return onlyAdministrators() ?? HttpResponse.json({ outcomes: repair.map(removed) });
  }),
];
