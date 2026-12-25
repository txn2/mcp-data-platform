import { http, HttpResponse } from "msw";

import type { ListedRun } from "@/api/automations/types";
import type { AgainValues, RunNumbers, RunPart } from "@/api/automations/runs";
import { automations, findAutomation, mayChange, runs, seenBy, signedIn, sortRuns, startRun, type MockAutomation, type MockRun } from "../../data/automations/store";
import { detailOf, postsOf } from "../../data/automations/details";
import { givenOf } from "../../data/automations/asks";
import { isAnalyst } from "../../data/projectStore";
import { mockList, type MockList } from "../../serverList";
import { ADMIN, gone, PORTAL, problem } from "./shared";

// The runs of all automations and of one (#3401, #3416), and what is done with one.

const OPEN = ["running", "queued", "waiting"];
const by = (value: (r: ListedRun) => number | string) => (a: ListedRun, b: ListedRun) => {
  const [x, y] = [value(a), value(b)];
  return typeof x === "number" ? x - (y as number) : x.localeCompare(y as string);
};

const LIST: MockList<ListedRun> = {
  text: (r) => [r.automation.display_name, r.automation.name, r.failure?.message, r.note],
  filters: {
    show: (r) => [r.attention ? "attention" : undefined, OPEN.includes(r.result) && r.result !== "waiting" ? "running" : undefined, r.result === "waiting" ? "to_approve" : undefined].filter(Boolean),
    result: (r) => [r.result],
    automation: (r) => [r.automation.id],
    started_by: (r) => [r.started_by],
    owner: (r) => [r.automation.owner],
    handler: (r) => [r.schedule_id],
  },
  times: { when: (r) => r.created_at },
  sorts: { started: by((r) => r.created_at), took: by((r) => r.duration_ms ?? -1), result: by((r) => r.result), files: by((r) => r.files ?? 0), version: by((r) => r.version), owner: by((r) => r.automation.owner ?? ""), name: by((r) => r.automation.display_name) },
  order: (a, b) => b.created_at.localeCompare(a.created_at),
  labels: { automation: (id) => findAutomation(id)?.name ?? id },
};

const KEPT_DAYS = 365;

export function listRuns(request: Request, from: MockRun[], more: object = {}) {
  sortRuns();
  const url = new URL(request.url);
  const hidden = url.searchParams.getAll("f.hide");
  url.searchParams.delete("f.hide");
  return mockList(new Request(url), from.filter((r) => !hidden.includes(r.automation.id)).map(seenBy), LIST, { kept_days: KEPT_DAYS, ...more });
}

export const findRun = (id: unknown) => runs.find((r) => r.id === String(id));
const failed = (r: MockRun) => ["failed", "refused", "not_responding"].includes(r.result);
const middle = (list: number[]) => list.sort((a, b) => a - b)[Math.floor(list.length / 2)];

const SPANS: Record<string, [hours: number, step: RunNumbers["step"], length: number]> = { "1h": [1, "5m", 300_000], "24h": [24, "hour", 3_600_000], "7d": [168, "day", 86_400_000], "30d": [720, "day", 86_400_000] };

export function numbersOf(at: string, among: MockRun[] = runs): RunNumbers {
  const days = /^(\d{4}-\d\d-\d\d)\.\.(\d{4}-\d\d-\d\d)$/.exec(at);
  const [hours, step, length] = SPANS[at] ?? [168, "day", 86_400_000];
  const to = days ? new Date(`${days[2]}T23:59:59`).getTime() : Date.now();
  const from = days ? new Date(`${days[1]}T00:00:00`).getTime() : step === "day" ? new Date(new Date(to - (hours - 24) * 3_600_000).setHours(0, 0, 0, 0)).getTime() : to - hours * 3_600_000;
  const within = (a: number, b: number) => among.filter((r) => { const t = new Date(r.created_at).getTime(); return t >= a && t < b; });
  const totals = (list: MockRun[]) => {
    const took = list.flatMap((r) => r.duration_ms ?? []);
    return { runs: list.filter((r) => r.result !== "skipped").length, failed: list.filter(failed).length, skipped: list.filter((r) => r.result === "skipped").length, ...(took.length && { usual_ms: middle([...took]), most_ms: Math.max(...took) }) };
  };
  const now = within(from, to);
  const parts = automations.map((a): RunPart => {
    const own = now.filter((r) => r.automation.id === a.id);
    const took = own.flatMap((r) => r.duration_ms ?? []);
    const missed = own.filter((r) => r.result === "skipped").length;
    return { id: a.id, name: a.code, display_name: a.name, runs: own.length, failed: own.filter(failed).length, missed, planned: own.length, ...(took.length && { usual_ms: middle([...took]), longest_ms: Math.max(...took) }) };
  });
  const most = (value: (p: RunPart) => number | undefined) => parts.filter((p) => value(p)).sort((a, b) => value(b)! - value(a)!).slice(0, 20);
  return {
    from: new Date(from).toISOString(),
    to: new Date(to).toISOString(),
    before_from: new Date(from - (to - from)).toISOString(),
    before_to: new Date(from).toISOString(),
    step,
    now: totals(now),
    before: totals(within(from - (to - from), from)),
    running: among.filter((r) => r.result === "running").length,
    queued: among.filter((r) => r.result === "queued").length,
    steps: Array.from({ length: Math.ceil((to - from) / length) }, (_, i) => {
      const own = within(from + i * length, from + (i + 1) * length);
      const [bad, skipped, done] = [own.filter(failed).length, own.filter((r) => r.result === "skipped").length, own.filter((r) => r.result === "done").length];
      return { start: new Date(from + i * length).toISOString(), done, skipped, failed: bad, other: own.length - bad - skipped - done };
    }),
    failed_most: most((p) => p.failed),
    most_runs: most((p) => p.runs),
    longest: most((p) => p.usual_ms),
    missed: most((p) => p.missed),
  };
}

/** What an earlier run was given. "Late orders" has changed since, "Invoice check" cannot run, and "Prices" was started by an event. */
export function againOf(a: MockAutomation, run: MockRun): AgainValues {
  const first = { values: run.params ?? givenOf(a.id), enter: [], new: [], gone: [], wrong: [], run_version: run.version, version: a.version };
  if (a.id === "au-late") return { ...first, enter: ["note"], new: ["limits"], gone: ["old_region"], wrong: [{ name: "order", reason: "An order number is ORD- and 5 digits, such as ORD-48210." }] };
  if (a.cannot) return { ...first, refusal: a.cannot };
  if (run.started_by === "event") return { ...first, event: { id: "evt-1", kind: "webhook", source: "store-system", received_at: run.created_at } };
  return first;
}

export const runHandlers = [
  http.get(`${PORTAL}/scripts/runs/list`, ({ request }) => listRuns(request, runs.filter((r) => r.can_open || !isAnalyst()))),
  http.get(`${ADMIN}/scripts/runs/numbers`, ({ request }) => HttpResponse.json(numbersOf(new URL(request.url).searchParams.get("at") ?? "7d"))),
  http.get(`${PORTAL}/scripts/:id/runs/list`, ({ params, request }) => {
    const own = runs.filter((r) => r.automation.id === params.id);
    const numbers = numbersOf("30d", own);
    return listRuns(request, own, { figures: { runs: numbers.now.runs, worked: numbers.now.runs - numbers.now.failed, failed: numbers.now.failed, usual_ms: numbers.now.usual_ms } });
  }),
  http.post(`${PORTAL}/scripts/:id/runs/:run/cancel`, ({ params }) => {
    const run = findRun(params.run);
    if (!run) return gone();
    if (!OPEN.includes(run.result)) return problem(409, "It has ended already.");
    if (run.result === "queued") Object.assign(run, { result: "stopped", finished_at: new Date().toISOString() });
    else {
      run.stopping = true;
      setTimeout(() => Object.assign(run, { result: "stopped", stopping: false, finished_at: new Date().toISOString(), duration_ms: 31_000, note: `Stopped by ${signedIn()}` }), 3000);
    }
    return HttpResponse.json({ outcome: "stopping", message: "It stops now." });
  }),
  http.get(`${PORTAL}/scripts/:id/runs/:run`, ({ params }) => {
    const [run, a] = [findRun(params.run), findAutomation(String(params.id))];
    if (!run || !a || run.automation.id !== a.id) return problem(404, "This run does not exist any more.");
    const all = detailOf(seenBy(run));
    if (mayChange(a.owner) || all.requested_by === signedIn()) return HttpResponse.json(all);
    const { params: _params, log: _log, outputs: _outputs, result: _result, state_read: _read, state_written: _written, state_revision: _revision, looked_note: _note, ...rest } = all;
    return HttpResponse.json({ ...rest, withheld: true, ...(run.failure && !all.error && { error_withheld: true }) });
  }),
  http.get(`${PORTAL}/scripts/:id/runs/:run/more`, ({ params }) => {
    const run = findRun(params.run);
    if (!run) return problem(404, "This run does not exist any more.");
    const newest = runs.find((r) => r.automation.id === run.automation.id && !["skipped", ...OPEN].includes(r.result));
    const later = newest && newest.created_at > run.created_at ? newest : undefined;
    const end = run.finished_at ? new Date(new Date(run.finished_at).getTime() + KEPT_DAYS * 86_400_000).toISOString() : undefined;
    return HttpResponse.json({ failure: seenBy(run).failure, kept_days: KEPT_DAYS, kept_until: end, gone_files: ["ast-gone"], ...(later && { newest_id: later.id, newest_status: detailOf(later).status, newest_looked: Boolean(later.looked_at) }) });
  }),
  http.get(`${PORTAL}/scripts/:id/runs/:run/posts`, ({ params }) => {
    const run = findRun(params.run);
    return run ? HttpResponse.json({ posts: postsOf(run) }) : problem(404, "This run does not exist any more.");
  }),
  http.put(`${PORTAL}/scripts/:id/runs/:run/looked`, async ({ params, request }) => {
    const run = findRun(params.run);
    if (!run) return gone();
    const { note } = (await request.json()) as { note: string };
    if (/BEGIN .*PRIVATE KEY|password=/i.test(note)) return problem(422, "The note looks as if it has a password or a key in it. Take it out.");
    Object.assign(run, { note, looked_at: new Date().toISOString(), looked_by: signedIn(), attention: false });
    return HttpResponse.json({ ...run });
  }),
  http.get(`${PORTAL}/scripts/:id/runs/:run/again`, ({ params }) => {
    const [run, a] = [findRun(params.run), findAutomation(String(params.id))];
    return run && a ? HttpResponse.json(againOf(a, run)) : gone();
  }),
  http.post(`${PORTAL}/scripts/:id/runs/:run/again`, async ({ params, request }) => {
    const a = findAutomation(String(params.id));
    if (!a) return gone();
    const { values } = (await request.json().catch(() => ({}))) as { values?: Record<string, unknown> };
    const run = startRun(a, { ...findRun(params.run)?.params, ...values });
    return HttpResponse.json({ run_id: run.id, status: "running", version: a.version }, { status: 202 });
  }),
];
