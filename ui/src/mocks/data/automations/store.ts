import type { Failure, HandlerType, ListedAutomation, ListedRun, LastRun, RunResult, ScheduleOf, StartedBy } from "@/api/automations/types";
import { isEvery, nextRuns, readCron, runsBetween } from "@/lib/scheduleCron";
import { isAnalyst, store as projects, ago } from "../projectStore";
import { settingsOf } from "./handlerSettings";
import { HERE, ME, SAM, SEEDS, type Seed } from "./seed";

export { ago, ME, SAM };

// What the mock server keeps about automations while the page is open:
// automations, what starts them, and their runs. Rows of lists are made of it.

export interface MockHandler {
  id: string;
  automation: string;
  type: HandlerType;
  enabled: boolean;
  added: string;
  cron_spec?: string;
  timezone?: string;
  ends_on?: string;
  args?: Record<string, unknown>;
  changed_by?: string;
  changed_at?: string;
  /** Anything else that is set for this kind. */
  settings: Record<string, unknown>;
}

export interface MockAutomation extends Omit<Seed, "id" | "starts" | "cron" | "last" | "projects" | "changed" | "description" | "zone" | "version" | "code"> {
  id: string;
  code: string;
  description: string;
  projects: string[];
  created_at: string;
  updated_at: string;
  version: number;
  /** What its address answers with, while the release of its application is behind. */
  released?: number;
  handlers: MockHandler[];
}

export type MockRun = ListedRun & { params?: Record<string, unknown> };

export const signedIn = () => (isAnalyst() ? "lisa.chang@example.com" : ME);
export const mayChange = (owner: string) => !isAnalyst() || owner === signedIn();

const MINUTE = 60_000;
export const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 60);

function handlersOf(s: Seed): MockHandler[] {
  let schedule = 0;
  return s.starts.map((type, i) => {
    const cron = type === "schedule" ? s.cron?.[schedule++] : undefined;
    return {
      id: `${s.id}-h${i + 1}`,
      automation: s.id,
      type,
      enabled: !s.paused && !s.handlersOff,
      added: ago(s.changed + 9000),
      ...(cron && { cron_spec: cron, timezone: s.zone ?? HERE, args: {}, changed_by: s.owner, changed_at: ago(s.changed) }),
      settings: type === "endpoint" || type === "form" ? { name: `${s.code ?? slug(s.name)}${type === "form" ? "-form" : ""}` } : settingsOf(`${s.id}-h${i + 1}`, type),
    };
  });
}

const made = ({ last: _last, starts: _starts, cron: _cron, changed, ...s }: Seed): Omit<MockAutomation, "handlers"> => ({
  ...s,
  code: s.code ?? slug(s.name),
  description: s.description ?? "",
  projects: s.projects ?? [],
  category: s.category ?? "",
  tags: s.tags ?? [],
  created_at: ago(changed + 300_000),
  updated_at: ago(changed),
  version: s.version ?? 3,
});

export const automations: MockAutomation[] = SEEDS.map((s) => ({ ...made(s), handlers: handlersOf(s) }));
export const findAutomation = (id: string) => automations.find((a) => a.id === id);
export const handlerOf = (id: string) => automations.flatMap((a) => a.handlers).find((h) => h.id === id);

const BY: Partial<Record<HandlerType, StartedBy>> = { schedule: "schedule", webhook: "event", data: "data", project: "project", watch: "watch", integration: "integration" };
const NOT_OVER: RunResult[] = ["running", "queued", "waiting"];

export const failureOf = (message: string): Failure => {
  const line = /^Line (\d+)/.exec(message)?.[1];
  return line
    ? { cause: "script", message: message.replace(/^Line \d+: /, ""), line: Number(line), reason: `The code stopped at line ${line}.`, advice: "One run can fail because of its data, and the next one can work. If it fails again at the same line, the code needs a correction." }
    : { cause: "connection", message, reason: message, advice: "Try it again later. If it keeps failing, ask an administrator to check the connection." };
};

export function runOf(a: MockAutomation, id: string, result: RunResult, minutes: number, by: StartedBy, more: Partial<MockRun> = {}): MockRun {
  const began = Date.now() - minutes * MINUTE;
  const took = 900 + ((id.length * 7919 + Math.round(minutes) * 131) % 190_000);
  const over = !NOT_OVER.includes(result) && result !== "not_responding";
  return {
    id,
    automation: { id: a.id, name: a.code, display_name: a.name, owner: a.owner },
    result,
    started_by: by,
    version: Math.max(1, a.version - Math.floor(minutes / 20_000)),
    created_at: new Date(began - 800).toISOString(),
    ...(result !== "queued" && { started_at: new Date(began).toISOString() }),
    ...(over && { finished_at: new Date(began + took).toISOString(), duration_ms: took }),
    files: result === "done" ? Math.floor(minutes) % 3 : 0,
    attention: result === "failed",
    can_open: mayChange(a.owner),
    can_change: mayChange(a.owner),
    ...more,
  };
}

/** The runs of its schedule in the last weeks, and one now and then by hand. */
function earlier(a: MockAutomation, before: number): MockRun[] {
  const handler = a.handlers.find((h) => h.cron_spec);
  const cron = handler && readCron(handler.cron_spec!, { lastDay: true });
  if (!cron || "error" in cron || isEvery(cron)) return [30, 95, 400].map((h, i) => runOf(a, `${a.id}-r${h}`, i === 1 && a.version > 4 ? "stopped" : "done", before + h * 60, BY[a.handlers[0]?.type ?? "schedule"] ?? "portal", { started_by: a.handlers.length ? BY[a.handlers[0]!.type] ?? "portal" : "portal" }));
  const now = Date.now();
  const fires = runsBetween(cron, handler.timezone!, now - 40 * 86_400_000, now - before * MINUTE - MINUTE).slice(-24).reverse();
  return fires.map((f, i) => {
    const minutes = (now - f.at) / MINUTE;
    const result: RunResult = (i * 7 + a.id.length) % 19 === 3 ? "failed" : (i + a.id.length) % 23 === 5 ? "skipped" : "done";
    return runOf(a, `${a.id}-s${Math.round(f.at / MINUTE)}`, result, minutes, "schedule", {
      schedule_id: handler.id,
      ...(result === "failed" && { failure: failureOf("The file could not be written."), attention: false, works_again: true }),
      ...(result === "skipped" && { note: "The run before was still working.", fires: 1 }),
    });
  });
}

function runsOf(a: MockAutomation, last: Seed["last"], looked?: string): MockRun[] {
  if (!last || a.library) return [];
  const [result, minutes, message] = last;
  const by = BY[a.handlers[0]?.type ?? "schedule"] ?? "portal";
  const first = runOf(a, `${a.id}-run`, result, minutes, a.handlers.length ? by : "portal", {
    ...(by === "schedule" && a.handlers[0] && { schedule_id: a.handlers[0].id }),
    ...(result === "failed" && message && { failure: failureOf(message) }),
    ...(["not_responding", "waiting"].includes(result) && message && { note: message }),
    ...(result === "waiting" && { request_id: "apr-prices" }),
    ...(result === "running" && { progress: { done: 3, total: 8, message: "Store 3 of 8" } }),
    ...(looked && { looked_at: ago(minutes - 20), looked_by: a.owner, note: looked, attention: false }),
  });
  return [first, ...earlier(a, minutes)];
}

// The runs that the notes, tickets and projects of other pages link to.
const LINKED: [string, string, RunResult, number][] = [["run-001", "script-001", "done", 2000], ["run-002", "script-001", "failed", 12_100], ["run-003", "script-002", "done", 21_000], ["run-004", "script-003", "done", 230]];

export const runs: MockRun[] = SEEDS.flatMap((s) => runsOf(findAutomation(s.id)!, s.last, s.looked));
runs.push(
  ...LINKED.map(([id, a, result, minutes]) => runOf(findAutomation(a)!, id, result, minutes, "portal", result === "failed" ? { failure: failureOf("Line 18: the field “region” is missing in the answer."), attention: false, works_again: true } : {})),
  runOf(findAutomation("au-prices")!, "au-prices-declined", "declined", 3100, "event", { note: "The prices of March are wrong." }),
  runOf(findAutomation("au-prices")!, "au-prices-approved", "approved", 4600, "event"),
  runOf(findAutomation("au-prices")!, "au-prices-withdrawn", "withdrawn", 6100, "event"),
  runOf(findAutomation("au-prices")!, "au-prices-expired", "expired", 9100, "event", { note: "Nobody answered within 7 days." }),
  runOf(findAutomation("au-invoice")!, "au-invoice-refused", "refused", 1500, "watch", { note: "The owner has no access to the connection “accounting”." }),
  runOf(findAutomation("au-invoice")!, "au-invoice-failed", "failed", 1700, "watch", { failure: failureOf("Line 4: the invoice has no supplier number.") }),
  runOf(findAutomation("au-late")!, "au-late-queued", "queued", 1, "tool"),
);

// What an administrator alone may read is left out for others: these runs work with the calls of other people.
const hides = (r: MockRun) => isAnalyst() && ["watch", "integration"].includes(r.started_by) && r.failure !== undefined;
export function seenBy(r: MockRun): MockRun {
  if (!hides(r)) return r;
  const { message: _message, reason, line, ...failure } = r.failure!;
  return { ...r, failure: { ...failure, line, withheld: true, reason: line ? reason : "A connection did not answer as expected.", advice: "Ask an administrator: what it said can be about the calls of other people, so only an administrator can read it." } };
}

export const sortRuns = () => runs.sort((a, b) => b.created_at.localeCompare(a.created_at));
sortRuns();

export function nextOf(h: MockHandler): string | undefined {
  const cron = readCron(h.cron_spec ?? "", { lastDay: true });
  if ("error" in cron) return undefined;
  const [next] = nextRuns(cron, h.timezone!, Date.now(), 1);
  return next && new Date(next.at).toISOString();
}

export function scheduleOf(a: MockAutomation, h: MockHandler): ScheduleOf {
  const next = h.enabled && !a.off ? (a.overdue ? ago(35) : nextOf(h)) : undefined;
  return { id: h.id, cron_spec: h.cron_spec!, timezone: h.timezone!, enabled: h.enabled, ...(next && { next_run_at: next }), ...(h.ends_on && { ends_on: h.ends_on }) };
}

export const lastRunOf = (id: string) => runs.find((run) => run.automation.id === id && run.result !== "skipped" && run.result !== "queued");

const STATUS: Partial<Record<RunResult, string>> = { done: "succeeded", approved: "succeeded", refused: "failed", not_responding: "running", waiting: "running", stopped: "canceled" };

const lastOf = (run: MockRun): LastRun => ({ id: run.id, status: STATUS[run.result] ?? run.result, created_at: run.created_at, started_at: run.started_at, finished_at: run.finished_at, failure: run.failure, looked_at: run.looked_at, looked_by: run.looked_by, note: run.note });

function stateOf(a: MockAutomation, last: MockRun | undefined): ListedAutomation["state"] {
  if (a.library) return "library";
  if (a.off) return "off";
  if (a.outdated) return "outdated";
  if (a.cannot) return "cannot_run";
  if (last?.result === "running" || last?.result === "waiting" || last?.result === "not_responding") return last.result;
  if (a.handlers.some((h) => h.cron_spec) && a.handlers.every((h) => !h.enabled)) return "paused";
  return last?.result === "failed" ? "failed" : "working";
}

const projectName = (id: string) => projects.get(id)?.summary.name;
export const projectsOf = (a: MockAutomation) => a.projects.flatMap((id) => (projectName(id) ? [{ id, name: projectName(id)! }] : []));

/** One automation as a row of the list. */
export function listed(a: MockAutomation): ListedAutomation & { attributes: [] } {
  const last = lastRunOf(a.id);
  const schedules = a.handlers.filter((h) => h.cron_spec).map((h) => scheduleOf(a, h));
  const kinds = [...new Set(a.handlers.map((h) => h.type))];
  const failed = last?.result === "failed" || last?.result === "not_responding";
  const next = schedules.map((s) => s.next_run_at).filter(Boolean).sort()[0];
  return {
    id: a.id,
    name: a.code,
    display_name: a.name,
    description: a.description,
    owner: a.owner,
    category: a.category ?? "",
    tags: a.tags ?? [],
    form: kinds.includes("form"),
    library: Boolean(a.library),
    version: a.version,
    created_at: a.created_at,
    updated_at: a.updated_at,
    state: stateOf(a, last),
    attention: Boolean(!a.off && !a.library && (a.cannot || (failed && !last?.looked_at))),
    can_change: mayChange(a.owner),
    cannot_run: a.cannot,
    superseded_by: a.instead,
    projects: projectsOf(a),
    attributes: [],
    starts: kinds.map((type) => ({ type, count: a.handlers.filter((h) => h.type === type).length, on: a.off ? 0 : a.handlers.filter((h) => h.type === type && h.enabled).length })),
    schedules,
    next_run_at: next,
    last_run: last && lastOf(last),
    failed_run_id: last?.result === "failed" ? last.id : undefined,
    behind: a.behind ? [{ library: "date-windows", version: 2, newest: 4 }] : [],
  };
}

let made_ = 1;
export const newId = (kind: string) => `${kind}-new-${made_++}`;

/** Starts a run by hand. It ends by itself, as the page would see it. */
export function startRun(a: MockAutomation, params?: Record<string, unknown>): MockRun {
  const run: MockRun = { ...runOf(a, newId("run"), "running", 0, "portal"), params };
  runs.unshift(run);
  setTimeout(() => {
    if (run.result !== "running") return;
    Object.assign(run, { result: "done", finished_at: new Date().toISOString(), duration_ms: 6400, files: 1 });
  }, 6000);
  return run;
}

export function addAutomation(a: Pick<MockAutomation, "name" | "code" | "description">, copy?: MockAutomation): MockAutomation {
  const now = new Date().toISOString();
  const one: MockAutomation = { id: newId("au"), owner: signedIn(), category: copy?.category ?? "", tags: copy?.tags ?? [], projects: [], created_at: now, updated_at: now, version: 1, handlers: [], ...a };
  automations.push(one);
  return one;
}

let first: { automations: MockAutomation[]; runs: MockRun[] } | undefined;
/** The automations, their handlers and their runs as they were first. */
export function resetMockAutomations(): void {
  // Taken at the first call: the other files of the mocks add theirs when they load.
  first ??= structuredClone({ automations, runs });
  const now = structuredClone(first);
  automations.splice(0, automations.length, ...now.automations);
  runs.splice(0, runs.length, ...now.runs);
}
