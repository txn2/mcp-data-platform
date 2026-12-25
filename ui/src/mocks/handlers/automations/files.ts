import { http, HttpResponse } from "msw";

import type { AutomationFile, Memory, MemoryValues } from "@/api/automations/files";
import { ago, ME, SAM, signedIn, type MockAutomation } from "../../data/automations/store";
import { mockList } from "../../serverList";
import { forOwner } from "./one";
import { PORTAL, problem } from "./shared";

// What an automation wrote, and what it remembers (#3420).

const WEEK = 7 * 24 * 60;
const f = (id: string, name: string, minutes: number, x: Partial<AutomationFile> = {}): AutomationFile => ({
  kind: "asset", id, name, owner: ME, content_type: "text/csv", created: true, first_at: ago(400 * 24 * 60), written_at: ago(minutes), times: 41, version: 41, ...x,
});

const LONG = `${"regional-sales-and-returns-of-every-store-".repeat(6).slice(0, 240)}.csv`;
const SOME = [
  f("ast-002", "Weekly sales by store", 1990, { content_type: "text/html" }),
  f("ast-001", "weekly-sales.csv", 1990),
  f("col-001", "Store reports", 1990, { kind: "collection", content_type: undefined, created: false }),
  f("res-001", "Sales plan 2026.xlsx", 22_150, { kind: "resource", content_type: "application/octet-stream", created: false, times: 9 }),
  f("ast-003", "Sales by region", 30_000, { owner: SAM, others: true, times: 12 }),
  f("ast-gone", "", 40_000, { deleted: true, times: 1 }),
];
const MANY = Array.from({ length: 260 }, (_, i) => f(`file-${i}`, i === 3 ? LONG : `Sales of week ${52 - (i % 52)}, ${2026 - Math.floor(i / 52)}.csv`, 60 + i * WEEK, { times: 1, kind: i % 13 === 5 ? "resource" : "asset" }));

const NONE = ["au-hours", "au-website", "au-longword"];
const filesOf = (a: MockAutomation) => (NONE.includes(a.id) ? [] : a.id === "au-longest" ? MANY : SOME);
const TIMES = (x: AutomationFile, y: AutomationFile) => (x.written_at < y.written_at ? -1 : 1);

const START: MemoryValues = { week: "2026-12-14", last_order: 4821903, returns_from: "2026-12-20", full_read: false, stores: [101, 102, 103, 104], regions: { north: 81, south: 64, west: 67 }, next_page: null, note: "Region 260 opens in January." };
const kept = new Map<string, Memory>();

function memoryOf(a: MockAutomation): Memory {
  if (!kept.has(a.id)) {
    const big = a.id === "au-longest" ? Object.fromEntries(Array.from({ length: 900 }, (_, i) => [`store_${100 + i}`, i % 3 ? "2026-12-14" : 1000 + i])) : START;
    kept.set(a.id, a.id === "au-website" ? { state: {}, revision: 0 } : { state: big, revision: 41, updated_at: ago(1990), run_id: "run-042" });
  }
  return kept.get(a.id)!;
}

function change(a: MockAutomation, state: MemoryValues) {
  const was = memoryOf(a);
  const now = new Date().toISOString();
  kept.set(a.id, { state, revision: was.revision + 1, updated_at: now, updated_by: signedIn(), replaced: { state: was.state, revision: was.revision, by: signedIn(), at: now } });
  return HttpResponse.json({ ...memoryOf(a), message: "State replaced." });
}

/** One name brings in a run that saves first. */
const CLASH = "mock_clash";

export const fileHandlers = [
  http.get(`${PORTAL}/scripts/:id/files/list`, forOwner((a, request) => mockList(request, filesOf(a), {
    text: (x) => [x.name, x.owner],
    filters: { kind: (x) => [x.deleted ? "deleted" : x.kind, x.others ? "others" : undefined] },
    sorts: { written: TIMES, times: (x, y) => x.times - y.times, name: (x, y) => (x.name < y.name ? -1 : 1) },
    order: (x, y) => TIMES(y, x),
  }))),
  http.get(`${PORTAL}/scripts/:id/state`, forOwner((a) => HttpResponse.json(memoryOf(a)))),
  http.put(`${PORTAL}/scripts/:id/state`, forOwner(async (a, request) => {
    const { state } = (await request.json()) as { state: MemoryValues };
    const was = memoryOf(a);
    if (CLASH in state && !("saved_by_run" in was.state)) kept.set(a.id, { state: { ...was.state, week: "2026-12-21", saved_by_run: true }, revision: was.revision + 1, updated_at: new Date().toISOString(), run_id: "run-042" });
    if (request.headers.get("If-Match") !== `"${memoryOf(a).revision}"`) return problem(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_at: memoryOf(a).updated_at });
    return change(a, state);
  })),
  http.delete(`${PORTAL}/scripts/:id/state`, forOwner((a) => change(a, {}))),
];
