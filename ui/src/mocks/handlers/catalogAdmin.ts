import { http, HttpResponse } from "msw";

import type { ApiDescription } from "@/api/admin/hooks/catalogDocuments";
import type { DataHubImport, SkippedItem } from "@/api/admin/hooks/catalogImports";
import type { ConnectionName, ScannedConnection, ScanSettings } from "@/api/admin/hooks/catalogScans";
import { descriptionText, mockDescriptions } from "../data/catalogDocuments";
import { importsNow, skippedBy, startImport, stopImport } from "../data/catalogImports";
import { partsOf, saveScanSettings, scanSettings, scansNow, startScan } from "../data/catalogScans";
import { mockList, type MockList } from "../serverList";

// The data catalog for administrators: scans and their settings (#3454), the
// descriptions of APIs (#3455) and imports from DataHub (#3456).

const PATH = "/api/v1/admin/catalog";
const PROBLEM = "urn:mcp-data-platform:problem:";

const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const by = <T>(key: (row: T) => string | number) => (a: T, b: T) => { const [x, y] = [key(a), key(b)]; return typeof x === "number" ? x - (y as number) : x.localeCompare(String(y)); };

const csv = (head: string[], rows: string[][]) => new HttpResponse([head, ...rows].map((r) => r.join(",")).join("\n"), { headers: { "Content-Type": "text/csv" } });

const RESULTS = ["failed", "partly", "nothing", "new", "complete"];
const KINDS: Record<string, string> = { trino: "Trino", api: "API", graphql: "GraphQL" };
type Scan = Omit<ScannedConnection, "id">;

const SCANS: MockList<Scan> = {
  text: (r) => [r.connection, KINDS[r.connection_kind], r.result, r.error, ...r.unread.flatMap((u) => [u.path, u.error])],
  filters: { result: (r) => [r.result], kind: (r) => [r.connection_kind], removed: (r) => [r.removed > 0 ? "yes" : "no"] },
  sorts: { result: by((r) => RESULTS.indexOf(r.result)), name: by((r) => r.connection), kind: by((r) => r.connection_kind), found: by((r) => r.found), removed: by((r) => r.removed), took: by((r) => r.took_seconds), finished: by((r) => r.finished_at ?? "") },
  order: (a, b) => RESULTS.indexOf(a.result) - RESULTS.indexOf(b.result) || a.connection.localeCompare(b.connection),
  labels: { kind: (v) => KINDS[v] ?? v },
};

const DESCRIPTIONS: MockList<ApiDescription> = {
  text: (d) => [d.filename, d.connection, d.format],
  filters: { connection: (d) => [`${d.connection_kind}/${d.connection}`], format: (d) => [d.format], state: (d) => [d.state] },
  sorts: { connection: by((d) => d.connection), name: by((d) => d.filename), size: by((d) => d.size_bytes), changes: by((d) => d.changes), changed: by((d) => d.updated_at) },
  order: by((d) => `${d.connection} ${d.filename}`),
  labels: { connection: (v) => v.slice(v.indexOf("/") + 1) },
};

const person = (r: DataHubImport) => (r.started_by.startsWith("platform (") ? "" : r.started_by);
const IMPORTS: MockList<DataHubImport> = {
  text: (r) => [r.source_url, person(r) || "The portal", r.status, r.error],
  times: { started: (r) => r.started_at },
  filters: { status: (r) => [r.status], started_by: (r) => [person(r)] },
  sorts: { started: by((r) => r.started_at), name: by((r) => r.source_url), written: by((r) => r.report?.aspects_written ?? 0), not_imported: by((r) => r.not_imported) },
  order: (a, b) => b.started_at.localeCompare(a.started_at),
};

const SKIPPED: MockList<SkippedItem> = {
  text: (s) => [s.name, s.kind, s.urn],
  filters: { code: (s) => [s.code], kind: (s) => [s.kind] },
  sorts: { name: by((s) => s.name), kind: by((s) => s.kind), reason: by((s) => s.code) },
};

const importOf = (id: unknown) => importsNow().runs.find((r) => r.id === id);
const noImport = () => refused(404, "no such import");

export const catalogAdminHandlers = [
  http.get(`${PATH}/scans/list`, ({ request }) => {
    const { items, more } = scansNow();
    return mockList(request, items, SCANS, more);
  }),
  http.get(`${PATH}/scans/list/export`, () => csv(["Connection", "Type", "Result"], scansNow().items.map((r) => [r.connection, KINDS[r.connection_kind]!, r.result]))),
  http.get(`${PATH}/scans/parts`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const words = (q.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
    const items = partsOf({ connection_kind: q.get("kind") as ConnectionName["connection_kind"], connection: q.get("connection") ?? "" }).filter((p) => words.every((w) => p.entry.toLowerCase().includes(w)));
    return HttpResponse.json({ items: items.slice(0, 200), total: items.length });
  }),
  http.post(`${PATH}/scans`, async ({ request }) => {
    const text = await request.text();
    if (!startScan(text ? (JSON.parse(text) as ConnectionName) : undefined)) return refused(404, "This connection cannot be scanned. It was deleted, or it does not start.");
    return HttpResponse.json({ status: "requested" }, { status: 202 });
  }),
  http.get(`${PATH}/settings`, () => HttpResponse.json(scanSettings())),
  http.put(`${PATH}/settings`, async ({ request }) => {
    const { version, updated_by, updated_at } = scanSettings();
    const based = request.headers.get("If-Match");
    if (based && based !== `"${version}"`) return refused(412, "this was changed since you opened it", { type: `${PROBLEM}changed-since`, changed_by: updated_by, changed_at: updated_at });
    return HttpResponse.json(saveScanSettings((await request.json()) as ScanSettings));
  }),

  http.get(`${PATH}/documents/list`, ({ request }) => mockList(request, mockDescriptions, DESCRIPTIONS)),
  http.get(`${PATH}/documents/:kind/:connection/:filename`, ({ params }) => {
    const text = descriptionText(String(params.kind), String(params.connection), String(params.filename));
    return text === undefined ? refused(404, "no such schema document") : new HttpResponse(text, { headers: { "Content-Type": "text/plain" } });
  }),

  http.get(`${PATH}/imports/list`, ({ request }) => {
    const { runs, ...more } = importsNow();
    return mockList(request, runs, IMPORTS, more);
  }),
  http.get(`${PATH}/imports/list/export`, () => csv(["DataHub", "Result", "Started"], importsNow().runs.map((r) => [r.source_url, r.status, r.started_at]))),
  http.post(`${PATH}/imports`, async ({ request }) => {
    const { url, token } = (await request.json()) as { url?: string; token?: string };
    const { configured } = importsNow();
    if (url?.includes("nowhere")) return refused(400, "The portal did not reach DataHub at this address. Check the address.", { type: `${PROBLEM}datahub-address` });
    if (url && token?.startsWith("wrong")) return refused(400, "DataHub did not accept this token. Make a new one there and type it here.", { type: `${PROBLEM}datahub-token` });
    const started = startImport(url ?? configured ?? "");
    return started ? HttpResponse.json(started, { status: 202 }) : refused(409, "an import is running");
  }),
  http.get(`${PATH}/imports/:id`, ({ params }) => {
    const one = importOf(params.id);
    return one ? HttpResponse.json(one) : noImport();
  }),
  http.post(`${PATH}/imports/:id/stop`, ({ params }) => (stopImport(String(params.id)) ? HttpResponse.json({ status: "stopping" }, { status: 202 }) : refused(409, "This import is not running any more."))),
  http.get(`${PATH}/imports/:id/skipped`, ({ params, request }) => {
    const one = importOf(params.id);
    return one ? mockList(request, skippedBy(one), SKIPPED) : noImport();
  }),
  http.get(`${PATH}/imports/:id/skipped.csv`, ({ params }) => {
    const one = importOf(params.id);
    if (!one) return noImport();
    const lines = skippedBy(one).map((s) => [s.kind, s.name, s.urn, s.code].map((v) => `"${v.replace(/"/g, '""')}"`).join(","));
    return new HttpResponse(["kind,name,urn,code", ...lines].join("\n"), { headers: { "Content-Type": "text/csv" } });
  }),
];
