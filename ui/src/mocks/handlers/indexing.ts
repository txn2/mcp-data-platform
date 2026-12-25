import { http, HttpResponse } from "msw";

import type { IndexFailure, IndexRun, RulesRun } from "@/api/admin/hooks/indexing";
import { INDEX_REASONS, mockEnded, mockFailures, mockIndexing, mockIndexMissing, mockKindOne, mockResultName, mockRetry, mockRuns, mockTakeOff, mockTriggerName } from "../data/indexing";
import { mockList, type MockList } from "../serverList";
import { noDatabase, problem } from "./answers";

// The Dashboard's Indexing tab (#3438, internal/admin/indexapi).
// localStorage["mock-persona"] = "no-database" has no embedding service.

const ADMIN = "/api/v1/admin";
const JOBS = `${ADMIN}/index-jobs`;
const reasonName = (v: string) => INDEX_REASONS[v]?.[0] ?? v;

const RUNS: MockList<IndexRun> = {
  text: (r) => [r.name],
  times: { at: (r) => r.at },
  filters: { kind: (r) => [r.kind], st: (r) => [r.result], by: (r) => [r.trigger], why: (r) => (r.reason ? [r.reason] : []), item: (r) => [`${r.kind}/${r.item_id}`] },
  sorts: { at: (a, b) => a.at.localeCompare(b.at), tries: (a, b) => a.tries - b.tries, kind: (a, b) => a.kind_name.localeCompare(b.kind_name), st: (a, b) => a.result.localeCompare(b.result) },
  labels: { kind: mockKindOne, st: mockResultName, by: mockTriggerName, why: reasonName },
};

const FAILED: MockList<IndexFailure> = {
  text: (f) => [f.name, f.error],
  times: { at: (f) => f.last_at },
  filters: { kind: (f) => [f.kind], why: (f) => [f.reason] },
  sorts: { at: (a, b) => a.last_at.localeCompare(b.last_at), name: (a, b) => a.name.localeCompare(b.name), tries: (a, b) => a.tries - b.tries, kind: (a, b) => a.kind.localeCompare(b.kind), why: (a, b) => a.reason.localeCompare(b.reason) },
  labels: { kind: mockKindOne, why: reasonName },
  id: (f) => f.key,
};

const NOT_THERE = "It is being indexed already, or it is not on the list any more.";
let rules: RulesRun = { started_at: new Date(Date.now() - 3_600_000).toISOString(), finished_at: new Date(Date.now() - 3_540_000).toISOString(), result: { examined: 2381, changed: 1204, cleared: 1190 } };

export const indexingHandlers = [
  http.get(`${JOBS}/overview`, () => {
    const all = mockIndexing();
    return HttpResponse.json(noDatabase() ? { ...all, service: { state: "none" }, failed: 0, reasons: [], work: { running: 0, waiting: 0, now: [], retrying: [], most_tries: 5 } } : all);
  }),
  http.get(`${JOBS}/runs/list`, ({ request }) => mockList(request, noDatabase() ? [] : mockRuns(), RUNS)),
  http.get(`${JOBS}/failed/list`, ({ request }) => mockList(request, noDatabase() ? [] : mockFailures(), FAILED)),
  http.get(`${JOBS}/ended`, ({ request }) => HttpResponse.json(mockEnded(new URL(request.url).searchParams.get("at") ?? "7d", noDatabase()))),
  http.post(`${JOBS}/failed/bulk`, async ({ request }) => {
    const { action, keys = [], reason } = (await request.json()) as { action: string; keys?: string[]; reason?: string };
    if (Boolean(reason) === keys.length > 0) return problem(400, "Name the items, or one reason.");
    if (reason) {
      const done = mockRetry((f) => f.reason === reason).length;
      return HttpResponse.json({ action, requested: done, applied: [], skipped: [], done });
    }
    const applied = action === "remove" ? mockTakeOff(keys) : mockRetry((f) => keys.includes(f.key));
    return HttpResponse.json({ action, requested: keys.length, applied, skipped: keys.filter((k) => !applied.includes(k)).map((id) => ({ id, reason: NOT_THERE })), done: applied.length });
  }),
  http.post(`${JOBS}/reindex`, async ({ request }) => {
    const { kind = "" } = (await request.json()) as { kind?: string };
    return HttpResponse.json({ status: "queued", enqueued: [], count: mockIndexMissing(kind) }, { status: 202 });
  }),

  http.get(`${ADMIN}/resources/index`, () => {
    // The rules take a few seconds.
    if (!rules.finished_at && Date.now() - Date.parse(rules.started_at) > 4_000) rules = { ...rules, finished_at: new Date().toISOString(), result: { examined: 2381, changed: 12, cleared: 3 } };
    return HttpResponse.json({ counts: { full: 412, metadata: 1873, none: 96, explicit: 38, content_bytes: 52_428_800, folders: 14 }, last_run: rules });
  }),
  http.post(`${ADMIN}/resources/index/reclassify`, () => {
    rules = { started_at: new Date().toISOString() };
    return HttpResponse.json(rules, { status: 202 });
  }),
];
