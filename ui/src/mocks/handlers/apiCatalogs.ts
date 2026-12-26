import { http, HttpResponse } from "msw";

import type { Catalog, CatalogState, DescriptionSettings, NewCatalog, NewDescription, OneCatalog, ReadDescription } from "@/api/admin/hooks/apiCatalogs";
import { mockAgo as ago } from "../data/access";
import { MOCK_ME } from "../data/accessPeople";
import { mockCatalogSeed, mockDescription, mockUses, mockVendorChangeSeed, type MockCatalog } from "../data/apiCatalogs";
import { mockCatalogOps } from "../data/operations";
import { mockList, mockPlace, type MockList } from "../serverList";
import { bulkAnswer, noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// API catalogs and their descriptions (#3457, #3458). A server without a
// database has none of these routes.

const BASE = "/api/v1/admin/api-catalogs";
const NONE = "there is no such API catalog";

let catalogs = mockCatalogSeed();
let changes = mockVendorChangeSeed();
let texts: Record<string, string> = {};

export function resetApiCatalogsMock() {
  catalogs = mockCatalogSeed();
  changes = mockVendorChangeSeed();
  texts = {};
}

const ORDER: CatalogState[] = ["search_failed", "change_waits", "not_checked", "no_description", "no_operations", "search_waiting", "search_preparing", "ready"];
const STATES: Record<CatalogState, string> = { search_failed: "Search could not be prepared", change_waits: "A change waits", not_checked: "Could not be checked", no_description: "No description", no_operations: "No operations", search_waiting: "Search waits", search_preparing: "Search is being prepared", ready: "Ready" };
const FORMATS: Record<string, string> = { openapi: "OpenAPI", swagger: "Swagger 2.0", wsdl: "SOAP (WSDL)", graphql: "GraphQL" };

const stateOf = (c: MockCatalog): CatalogState => ORDER.find((s) => c.api_descriptions.some((d) => d.state === s)) ?? "no_description";

function rowOf(c: MockCatalog): Catalog {
  const { api_descriptions: descriptions, version_no, knowledge: _, ...row } = c;
  return { ...row, state: stateOf(c), operations: descriptions.reduce((n, d) => n + d.operations, 0), descriptions: descriptions.length, formats: [...new Set(descriptions.map((d) => d.format))], revision: String(version_no) };
}

const text = (a?: string, b?: string) => (a ?? "").localeCompare(b ?? "", undefined, { numeric: true, sensitivity: "base" });
const byName = (a: Catalog, b: Catalog) => text(a.name, b.name) || text(b.version, a.version);
const byState = (a: Catalog, b: Catalog) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state) || byName(a, b);

const list: MockList<Catalog> = {
  rows: "catalogs",
  id: (c) => c.id,
  text: (c) => [c.name, c.version, c.description, c.id, ...c.connections.map((x) => x.name)],
  filters: { state: (c) => [c.state], format: (c) => c.formats, used: (c) => [c.connections.length ? "yes" : "no"] },
  sorts: { state: byState, name: byName, version: (a, b) => text(a.version, b.version), operations: (a, b) => a.operations - b.operations, connections: (a, b) => a.connections.length - b.connections.length, added: (a, b) => text(a.added_at, b.added_at) },
  order: byState,
  labels: { state: (v) => STATES[v as CatalogState] ?? v, format: (v) => FORMATS[v] ?? v, used: (v) => (v === "yes" ? "Used" : "Not used") },
};

function detailOf(c: MockCatalog): OneCatalog {
  const others = catalogs.filter((o) => o !== c && o.name === c.name).map(rowOf);
  return { ...rowOf(c), api_descriptions: c.api_descriptions, knowledge: c.knowledge, versions: others.map((o) => ({ id: o.id, version: o.version, operations: o.operations, connections: o.connections.length })) };
}

const find = (id: unknown) => catalogs.find((c) => c.id === id);
const slug = (words: string) => words.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

function newID(name: string, version: string) {
  const id = slug(`${name} ${version}`) || "catalog";
  return find(id) ? `${id}-2` : id;
}

/** The catalog a request changes, or the refusal of it. */
function changing(id: unknown): MockCatalog | Response {
  const c = find(id);
  if (!c) return problem(404, NONE);
  return c.portal ? problem(409, "This catalog belongs to the portal. Make a copy of it to change it.") : c;
}

function changed(c: MockCatalog) {
  c.version_no++;
  c.changed_by = MOCK_ME;
  c.changed_at = new Date().toISOString();
}

const refusedAt = (field: string, detail: string, status = 400) => problem(status, detail, { type: `urn:mcp-data-platform:problem:${field}` });

type Source = { url?: string; content?: string; file?: boolean };

/** Addresses with "gone" in them do not answer, and a text needs to say what it is. */
function readSource(source: Source): ReadDescription | Response {
  if (source.url?.includes("gone")) return refusedAt("url", "The URL did not respond. Check the URL, or upload a file.");
  const content = source.content ?? "openapi: 3.0.3";
  if (!/openapi|swagger|definitions|type\s+Query/.test(content)) return refusedAt(source.url === undefined ? "content" : "url", "This is not a description of an API. The portal reads OpenAPI, Swagger 2.0, WSDL and GraphQL.");
  const kind = /type\s+Query/.test(content) ? "graphql" : content.includes("definitions") ? "wsdl" : "openapi";
  return { title: "Delivery API", version: "2.0", summary: "Parcels and carriers.", format: { graphql: "GraphQL", wsdl: "WSDL, changed to OpenAPI by the portal", openapi: "OpenAPI 3.0" }[kind], kind, operations: 24, example: { method: "GET", url: "https://api.delivery.example/v2/parcels", path: "/parcels" } };
}

function describe(name: string, input: NewDescription, read: ReadDescription) {
  const url = "url" in input ? input.url : undefined;
  return mockDescription(name, input.title || read.title || name, read.operations, {
    url, source: url ? "url" : "file" in input && input.file ? "file" : "text", format: read.kind, says: read, own_title: input.title || undefined, own_summary: input.summary || undefined,
    summary: input.summary || read.summary, base_path: input.base_path || undefined, in_use_since: new Date().toISOString(), state: "search_waiting", search: { state: "waiting", done: 0 },
    looks: { every_seconds: input.every_seconds ?? (url ? 86_400 : 0), ask_first: input.ask_first ?? true, vendor_url: input.vendor_url, next: ago(-1) },
  });
}

const catalogRoutes = [
  http.get(`${BASE}/list`, ({ request }) => (noDatabase() ? problem(404, "404 page not found") : mockList(request, catalogs.map(rowOf), list, { by_meaning: true }))),

  http.get(`${BASE}/name-available`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const [name, version, id, except] = ["name", "version", "id", "except"].map((k) => q.get(k) ?? "");
    const same = catalogs.filter((c) => c.id !== except && c.name.toLowerCase() === name!.toLowerCase());
    const taken = same.some((c) => c.version === version);
    const field = taken ? "version" : id && find(id) ? "id" : undefined;
    const reason = field === "version" ? `“${name}” already has a version ${version}. Enter another version.` : field && `The ID ${id} is already in use. Enter another ID.`;
    return HttpResponse.json({ available: !field, field, reason, versions: same.length, id: id || newID(name!, version!) });
  }),

  http.post(`${BASE}/read-description`, async ({ request }) => {
    const body = (await request.json()) as Source & { catalog?: string; spec?: string };
    const read = readSource(body);
    if (read instanceof Response || !body.catalog) return read instanceof Response ? read : HttpResponse.json(read);
    const report = mockVendorChangeSeed()["shop-3/default"]![0]!.report;
    return HttpResponse.json({ ...read, difference: { ...report, used_by: mockUses[`${body.catalog}/${body.spec}`] ?? [], used_operations: 2 } });
  }),

  http.post(`${BASE}/add`, async ({ request }) => {
    const { name, version, description, id, api_description: first } = (await request.json()) as NewCatalog;
    if (catalogs.some((c) => c.name.toLowerCase() === name.toLowerCase() && c.version === version)) return refusedAt("version", `“${name}” already has a version ${version}. Enter another version.`, 409);
    const read = first && readSource(first);
    if (read instanceof Response) return read;
    const added: MockCatalog = { id: id || newID(name, version), name, version, description, connections: [], added_by: MOCK_ME, added_at: new Date().toISOString(), knowledge: false, version_no: 1, api_descriptions: first && read ? [describe("default", first, read)] : [] };
    catalogs.push(added);
    return HttpResponse.json(detailOf(added), { status: 201 });
  }),

  http.get(`${BASE}/:id/detail`, ({ params, request }) => {
    const c = noDatabase() ? undefined : find(params.id);
    return c ? HttpResponse.json({ ...detailOf(c), place: mockPlace(request, catalogs.map(rowOf), list, c.id) }) : problem(404, NONE);
  }),

  http.patch(`${BASE}/:id`, async ({ params, request }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    const refused = stale(request, c.version_no, "lisa.chang@example.com");
    if (refused) return refused;
    Object.assign(c, await request.json());
    changed(c);
    return HttpResponse.json(detailOf(c));
  }),

  http.post(`${BASE}/:id/copy`, async ({ params, request }) => {
    const c = find(params.id);
    if (!c) return problem(404, NONE);
    const { version, id } = (await request.json()) as { version: string; id?: string };
    if (catalogs.some((o) => o.name === c.name && o.version === version)) return refusedAt("version", `“${c.name}” already has a version ${version}. Enter another version.`, 409);
    const copy: MockCatalog = { ...structuredClone(c), id: id || newID(c.name, version), version, portal: undefined, connections: [], knowledge: false, added_by: MOCK_ME, added_at: new Date().toISOString(), changed_by: undefined, changed_at: undefined, version_no: 1 };
    copy.api_descriptions.forEach((d) => Object.assign(d, { waiting: undefined, looks: undefined, state: d.state === "change_waits" ? "ready" : d.state }));
    catalogs.push(copy);
    return HttpResponse.json(detailOf(copy), { status: 201 });
  }),

  http.get(`${BASE}/:id/missing-in/:other`, ({ params }) => {
    const ops = mockCatalogOps(String(params.id)).ops.slice(0, params.other === "shop-2" ? 3 : 0);
    return HttpResponse.json({ total: ops.length, operations: ops.map(({ operation_id: id, method, path, summary }) => ({ id, method, path, summary })), used_by: ops.length ? mockUses["shop-3/default"] : [] });
  }),

  http.post(`${BASE}/:id/move-connections`, async ({ params, request }) => {
    const { to, connections } = (await request.json()) as { to: string; connections: string[] };
    const [from, target] = [find(params.id), find(to)];
    if (!from || !target) return problem(404, NONE);
    return bulkAnswer({ action: "move", ids: connections }, (id) => {
      const one = from.connections.find((c) => `${c.kind}/${c.name}` === id);
      if (!one) return "It uses another catalog by now.";
      if (one.file) return "It is set in the configuration file of the server.";
      from.connections = from.connections.filter((c) => c !== one);
      target.connections = [...target.connections, one];
      return undefined;
    });
  }),

  http.delete(`${BASE}/:id`, ({ params }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    if (c.connections.length) return problem(409, `This catalog is used by ${c.connections.map((x) => x.name).join(", ")}.`);
    catalogs = catalogs.filter((o) => o !== c);
    return new HttpResponse(null, { status: 204 });
  }),
];

/** The description a request changes with its catalog, or the refusal of it. */
function describing(params: Record<string, unknown>) {
  const c = changing(params.id);
  if (c instanceof Response) return c;
  const d = c.api_descriptions.find((x) => x.name === params.spec);
  return d ? { c, d } : problem(404, "there is no such description");
}

const descriptionRoutes = [
  http.post(`${BASE}/:id/specs`, async ({ params, request }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    const input = (await request.json()) as NewDescription;
    const read = readSource(input as Source);
    if (read instanceof Response) return read;
    const name = input.name || (c.api_descriptions.length ? slug(input.title || read.title || "api") : "default");
    if (c.api_descriptions.some((d) => d.name === name)) return refusedAt("name", `This catalog already has a description named “${name}”. Enter another name.`, 409);
    c.api_descriptions = [...c.api_descriptions, describe(name, input, read)];
    changed(c);
    return HttpResponse.json(detailOf(c), { status: 201 });
  }),

  http.patch(`${BASE}/:id/specs/:spec`, async ({ params, request }) => {
    const found = describing(params);
    if (found instanceof Response) return found;
    const { c, d } = found;
    const refused = stale(request, d.revision, "lisa.chang@example.com");
    if (refused) return refused;
    const s = (await request.json()) as DescriptionSettings;
    const looks = d.looks ?? { every_seconds: 0, ask_first: true };
    Object.assign(d, {
      ...(s.title !== undefined && { own_title: s.title || undefined, title: s.title || d.says.title }),
      ...(s.summary !== undefined && { own_summary: s.summary || undefined, summary: s.summary || d.says.summary }),
      ...(s.base_path !== undefined && { base_path: s.base_path || undefined }),
      looks: { ...looks, every_seconds: s.every_seconds ?? looks.every_seconds, ask_first: s.ask_first ?? looks.ask_first, vendor_url: s.vendor_url ?? looks.vendor_url },
      revision: String(Number(d.revision) + 1),
    });
    return HttpResponse.json(detailOf(c));
  }),

  http.post(`${BASE}/:id/specs/:spec/replace`, async ({ params, request }) => {
    const found = describing(params);
    if (found instanceof Response) return found;
    const { c, d } = found;
    const refused = stale(request, d.revision, "lisa.chang@example.com");
    if (refused) return refused;
    const source = (await request.json()) as Source;
    const read = readSource(source);
    if (read instanceof Response) return read;
    const was = structuredClone(d);
    Object.assign(d, { says: read, title: d.own_title ?? read.title, operations: read.operations, format: read.kind, source: source.url ? "url" : source.file ? "file" : "text", url: source.url, waiting: undefined, state: "ready", in_use_since: new Date().toISOString(), revision: String(Number(d.revision) + 1) });
    texts[`${c.id}/${d.name}`] = source.content ?? "";
    return HttpResponse.json({ ...detailOf(c), undo: mockUndo(() => Object.assign(d, was, { revision: String(Number(d.revision) + 1) })) });
  }),

  http.get(`${BASE}/:id/specs/:spec/used-by`, ({ params }) => {
    const data = mockUses[`${params.id}/${params.spec}`] ?? [];
    return HttpResponse.json({ data, total: data.length });
  }),

  http.delete(`${BASE}/:id/specs/:spec`, ({ params }) => {
    const found = describing(params);
    if (found instanceof Response) return found;
    found.c.api_descriptions = found.c.api_descriptions.filter((d) => d !== found.d);
    changed(found.c);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(`${BASE}/:id/specs/:spec`, ({ params }) => {
    const d = find(params.id)?.api_descriptions.find((x) => x.name === params.spec);
    if (!d) return problem(404, "there is no such description");
    const ops = mockCatalogOps(String(params.id)).ops.map((o) => `  ${o.path}:\n    ${o.method.toLowerCase()}:\n      operationId: ${o.operation_id}\n      summary: ${o.summary}`);
    return HttpResponse.json({ spec_name: d.name, content: texts[`${params.id}/${params.spec}`] || `openapi: 3.0.3\ninfo:\n  title: ${d.says.title}\n  version: "${d.says.version ?? ""}"\npaths:\n${ops.join("\n")}\n` });
  }),

  http.post(`${BASE}/:id/specs/:spec/refresh`, ({ params }) => {
    const found = describing(params);
    if (found instanceof Response) return found;
    const { d } = found;
    if (d.state === "not_checked") return problem(502, "the address answered 503");
    if (d.looks) d.looks.last = new Date().toISOString();
    return HttpResponse.json({ spec_name: d.name, source_kind: "url", operation_count: d.operations, not_modified: !d.waiting });
  }),

  http.post(`${BASE}/:id/specs/:spec/reembed`, ({ params }) => {
    const found = describing(params);
    if (found instanceof Response) return found;
    Object.assign(found.d, { state: "search_waiting", search: { state: "waiting", done: 0 } });
    return HttpResponse.json({ status: "queued" }, { status: 202 });
  }),
];

const changeRoutes = [
  http.get(`${BASE}/:id/specs/:spec/changes`, ({ params }) => HttpResponse.json({ changes: changes[`${params.id}/${params.spec}`] ?? [] })),

  ...(["apply", "discard"] as const).map((decision) =>
    http.post(`${BASE}/:id/specs/:spec/changes/:change/${decision}`, ({ params }) => {
      const found = describing(params);
      if (found instanceof Response) return found;
      const change = (changes[`${params.id}/${params.spec}`] ?? []).find((c) => c.id === params.change);
      if (!change) return problem(404, "there is no such change");
      if (change.status !== "pending") return problem(409, "this change was decided already", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: change.decided_by, changed_at: change.decided_at });
      const { d } = found;
      Object.assign(change, { status: decision === "apply" ? "applied" : "discarded", decided_by: MOCK_ME, decided_at: new Date().toISOString() });
      if (decision === "apply") Object.assign(d, { says: { ...d.says, version: change.report.to_version }, in_use_since: new Date().toISOString(), operations: d.operations + change.report.added.length - change.report.removed.length });
      Object.assign(d, { waiting: undefined, state: "ready" });
      return HttpResponse.json(decision === "apply" ? { spec_name: d.name, source_kind: "url", operation_count: d.operations, not_modified: false, change } : { status: "discarded" });
    }),
  ),
];

export const apiCatalogHandlers = [...catalogRoutes, ...descriptionRoutes, ...changeRoutes];
