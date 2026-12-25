import type { Answers, ApiActivity, ApiTimes, CallActivity, CallNumbers, CallShare, CallShares, CallsBy, CopyHistory, Health, HealthCopy } from "@/api/admin/hooks/dashboard";
import { mockConnectionInstances } from "./connections";
import { mockEvents, type MockEvent } from "./events";

// The numbers of the Dashboard (#3435 to #3437). Those of the calls are counted
// from the recorded events, so each of them agrees with the list it leads to.

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const MIB = 1024 * 1024;

interface Span {
  from: number;
  to: number;
  step: "5m" | "15m" | "hour" | "day";
  starts: number[];
}

const STEPS = { "5m": 5 * MINUTE, "15m": 15 * MINUTE, hour: HOUR, day: DAY };
const midnight = (t: number) => new Date(t).setHours(0, 0, 0, 0);

function stepsOf(from: number, to: number, step: Span["step"]): number[] {
  const starts: number[] = [];
  // Days are the reader's days, whose length is not always 24 hours.
  for (let t = from; t < to; t = step === "day" ? new Date(t).setDate(new Date(t).getDate() + 1) : t + STEPS[step]) starts.push(t);
  return starts;
}

/** What `at` asks for, up to now. */
export function mockSpan(at: string, now = Date.now()): Span {
  const days = /^(\d{4}-\d\d-\d\d)\.\.(\d{4}-\d\d-\d\d)$/.exec(at);
  const last = /^(\d+)([hd])$/.exec(at);
  if (days) {
    const from = new Date(`${days[1]}T00:00:00`).getTime();
    const to = Math.min(now, new Date(`${days[2]}T00:00:00`).getTime() + DAY);
    const step = to - from <= 2 * DAY ? "hour" : "day";
    return { from, to, step, starts: stepsOf(from, to, step) };
  }
  const long = Number(last?.[1] ?? 7) * (last?.[2] === "h" ? HOUR : DAY);
  if (long > DAY) {
    const from = midnight(now - long + DAY);
    return { from, to: now, step: "day", starts: stepsOf(from, now, "day") };
  }
  const step = long <= HOUR ? "5m" : long <= 6 * HOUR ? "15m" : "hour";
  const end = Math.ceil(now / STEPS[step]) * STEPS[step];
  return { from: end - long, to: now, step, starts: stepsOf(end - long, now, step) };
}

const iso = (t: number) => new Date(t).toISOString();
const share = (list: number[], of: number) => (list.length === 0 ? undefined : list[Math.min(list.length - 1, Math.floor(list.length * of))]);

function numbersOf(events: MockEvent[]): CallNumbers {
  const failed = events.filter((e) => e.result === "failed").length;
  const held = events.filter((e) => e.result === "waited").length;
  const took = events.filter((e) => e.result !== "waited").map((e) => e.took_ms).sort((a, b) => a - b);
  const done = took.length;
  return {
    calls: events.length, failed, held, people: new Set(events.map((e) => e.person)).size, tools: new Set(events.map((e) => e.tool)).size,
    ...(done > 0 && { success_rate: (done - failed) / done, average_ms: took.reduce((a, b) => a + b, 0) / done, median_ms: share(took, 0.5), p95_ms: share(took, 0.95), enriched: events.filter((e) => e.background).length / done }),
  };
}

const LISTED = 10;

function sharesOf(events: MockEvent[], valueOf: (e: MockEvent) => string | undefined, nameOf: (e: MockEvent) => string | undefined): CallShares {
  const all = new Map<string, CallShare>();
  for (const e of events) {
    const value = valueOf(e);
    if (value === undefined) continue;
    const at = all.get(value) ?? { value, name: nameOf(e), calls: 0, failed: 0 };
    all.set(value, { ...at, calls: at.calls + 1, failed: at.failed + (e.result === "failed" ? 1 : 0) });
  }
  const sorted = [...all.values()].sort((a, b) => b.calls - a.calls);
  const rest = sorted.slice(LISTED);
  const sum = (key: "calls" | "failed") => rest.reduce((n, r) => n + r[key], 0);
  return { items: sorted.slice(0, LISTED), others: rest.length, others_calls: sum("calls"), others_failed: sum("failed") };
}

const BY: Record<CallsBy, [(e: MockEvent) => string | undefined, (e: MockEvent) => string | undefined]> = {
  tool: [(e) => e.tool, (e) => e.title],
  reason: [(e) => (e.result === "failed" ? e.reason : undefined), (e) => e.reason_name],
  person: [(e) => e.person, () => undefined],
  persona: [(e) => e.persona ?? "", (e) => e.persona],
  source: [(e) => e.source, (e) => e.source_name],
  kind: [(e) => e.kind, (e) => e.kind_name],
};

const within = (from: number, to: number, tool?: string) => mockEvents().filter((e) => Date.parse(e.at) >= from && Date.parse(e.at) < to && (!tool || e.tool === tool));

/** The numbers of all calls, or of one tool. */
export function mockCallActivity(at: string, tool?: string): CallActivity {
  const { from, to, step, starts } = mockSpan(at);
  const events = within(from, to, tool);
  const long = to - from;
  return {
    from: iso(from), to: iso(to), step, now: numbersOf(events), kept_days: 90, recording: true, tools: 61, other: [],
    before: long > 40 * DAY ? undefined : numbersOf(within(from - long, from, tool)),
    steps: starts.map((start, i) => {
      const n = numbersOf(within(start, starts[i + 1] ?? to, tool));
      return { at: iso(start), worked: n.calls - n.failed - n.held, held: n.held, failed: n.failed, median_ms: n.median_ms, p95_ms: n.p95_ms };
    }),
    by: Object.fromEntries(Object.entries(BY).map(([key, [value, name]]) => [key, sharesOf(events, value, name)])) as CallActivity["by"],
  };
}

/** Between 0 and 1, the same for the same words. */
function chance(...words: (string | number)[]): number {
  let n = 2166136261;
  for (const c of words.join("/")) n = Math.imul(n ^ c.charCodeAt(0), 16777619);
  return ((n ^ (n >>> 15)) >>> 0) / 4294967296;
}

/** How busy an hour of the day is. */
const busy = (t: number) => {
  const d = new Date(t);
  const hour = d.getHours();
  return (hour >= 8 && hour < 18 ? 1 : 0.18) * (d.getDay() % 6 === 0 ? 0.3 : 1);
};

export function mockHours(of: "calls" | "came_in") {
  const last = Math.floor(Date.now() / HOUR) * HOUR;
  const starts = Array.from({ length: 168 }, (_, i) => last - (167 - i) * HOUR);
  if (of === "came_in") return starts.map((t) => ({ at: iso(t), count: Math.round(140 * busy(t) * (0.6 + chance("in", t))) }));
  return starts.map((t) => ({ at: iso(t), count: within(t, t + HOUR).length }));
}

const NOTHING: Answers = { requests: 0, answered: 0, refused: 0, failed_there: 0, no_answer: 0 };
const add = (a: Answers, b: Answers): Answers => ({ requests: a.requests + b.requests, answered: a.answered + b.answered, refused: a.refused + b.refused, failed_there: a.failed_there + b.failed_there, no_answer: a.no_answer + b.no_answer });

/** The one that fails now. */
export const FAILING = "acme-billing-api";
const QUIET = "acme-ledger-api";

function requestsOf(name: string, start: number, long: number): Answers {
  let n = 0;
  for (let t = start; t < start + long; t += HOUR) n += (name === QUIET ? 0 : 30 + 60 * chance(name)) * busy(t) * (0.7 + 0.6 * chance(name, t)) * Math.min(1, long / HOUR);
  const requests = Math.round(n);
  const failing = name === FAILING && start + long > Date.now() - 6 * HOUR ? 0.19 : 0.008;
  const [refused, failed_there, no_answer] = [Math.round(requests * 0.03), Math.round(requests * failing), Math.round(requests * 0.002)];
  return { requests, refused, failed_there, no_answer, answered: requests - refused - failed_there - no_answer };
}

const timesOf = (name: string, at: number): ApiTimes => {
  const half = 120 + 90 * chance(name, "half", at);
  return { half_ms: half, p95_ms: half * (4 + chance(name, "p95", at)), p99_ms: half * (9 + 3 * chance(name, "p99", at)) };
};

/** Splits what a connection sent over some names, the first the most. */
function split<T extends object>(whole: Answers, parts: T[]): (T & Answers)[] {
  let left = whole;
  return parts.map((part, i) => {
    const take = i === parts.length - 1 ? 1 : 0.45;
    const of = (n: number) => Math.round(n * take);
    const mine = { answered: of(left.answered), refused: of(left.refused), failed_there: of(left.failed_there), no_answer: of(left.no_answer) };
    const got = { ...mine, requests: mine.answered + mine.refused + mine.failed_there + mine.no_answer };
    left = { requests: left.requests - got.requests, answered: left.answered - got.answered, refused: left.refused - got.refused, failed_there: left.failed_there - got.failed_there, no_answer: left.no_answer - got.no_answer };
    return { ...part, ...got };
  });
}

const ENDPOINTS = [
  { key: "GET /v1/invoices", method: "GET", path: "/v1/invoices", operation: "listInvoices" },
  { key: "GET /v1/invoices/{id}", method: "GET", path: "/v1/invoices/{id}", operation: "getInvoice" },
  { key: "POST /v1/customers/{customer}/subscriptions/{subscription}/items/{item}/usage-records", method: "POST", path: "/v1/customers/{customer}/subscriptions/{subscription}/items/{item}/usage-records", operation: "createUsageRecord" },
  { key: "other" },
  { key: "not-measured" },
];
const CALLERS = [{ kind: "key" as const, name: "nightly-export" }, { kind: "people" as const }, { kind: "script" as const }, { kind: "unknown" as const }];
const PERSONAS = [{ name: "data-engineer" }, { name: "inventory-analyst" }, { name: "" }];

interface Api {
  name: string;
  kind: string;
  description?: string;
  gone: boolean;
  gone_at?: string;
}

const apis = (): Api[] => [
  ...mockConnectionInstances.filter((c) => c.kind === "api" || c.kind === "graphql").map((c) => ({ name: c.name, kind: c.kind, description: c.description, gone: false })),
  { name: "acme-legacy-erp", kind: "api", gone: true, gone_at: iso(Date.now() - 9 * DAY) },
];

/** The numbers of connected APIs. Nothing for a connection that is not there. */
export function mockApiActivity(at: string, connection?: string, endpoint?: string): ApiActivity | undefined {
  const { from, to, step, starts } = mockSpan(at);
  const long = to - from;
  const known = apis();
  const names = connection ? [connection] : known.map((a) => a.name);
  if (connection && !known.some((a) => a.name === connection)) return undefined;
  const part = endpoint ? 0.45 : 1;
  const one = (name: string, start: number, length: number) => {
    const all = requestsOf(name, start, length);
    return part === 1 ? all : split(all, [{}, {}])[0]!;
  };
  const everything = (start: number, length: number) => names.map((n) => one(n, start, length)).reduce(add, NOTHING);
  const cameIn = (start: number, length: number) => (connection ? {} : { came_in: Math.round(everything(start, length).requests * 0.4) });
  const steps = starts.map((start, i) => ({ at: iso(start), measured: true, ...everything(start, (starts[i + 1] ?? to) - start), ...timesOf(names[0]!, start) }));
  const now = steps.map(({ requests, answered, refused, failed_there, no_answer }) => ({ requests, answered, refused, failed_there, no_answer })).reduce(add, NOTHING);
  const answer: Omit<ApiActivity, "personas"> = {
    metrics: "on", from: iso(from), to: iso(to), step, kept_days: 30, steps,
    now: { ...now, ...timesOf(names[0]!, from), ...(connection ? {} : { came_in: Math.round(now.requests * 0.4) }) },
    before: long > 15 * DAY ? undefined : { ...everything(from - long, long), ...timesOf(names[0]!, from - long), ...cameIn(from - long, long) },
  };
  const rowOf = (a: Api) => ({ ...a, ...starts.map((s, i) => requestsOf(a.name, s, (starts[i + 1] ?? to) - s)).reduce(add, NOTHING) });
  if (!connection) return { ...answer, connections: known.map(rowOf), personas: split(now, PERSONAS) };
  const row = rowOf(known.find((a) => a.name === connection)!);
  const asked = ENDPOINTS.find((e) => e.key === endpoint);
  return { ...answer, connection: row, personas: split(now, PERSONAS), callers: split(now, CALLERS), ...(endpoint ? { endpoint: { ...(asked ?? { key: endpoint }), ...now } } : { endpoints: split(now, ENDPOINTS) }) };
}

const COPIES: HealthCopy[] = [
  { name: "mcp-data-platform-6c9f7d8b5-2xkqv", state: "running", version: "v1.200.0", started_at: iso(Date.now() - 3 * DAY), cpu: 0.4, cpu_limit: 2, memory_bytes: 412 * MIB, memory_limit_bytes: 1024 * MIB, busy: 3, heap_bytes: 180 * MIB, goroutines: 412 },
  { name: "mcp-data-platform-6c9f7d8b5-9wlzt", state: "memory", version: "v1.200.0", started_at: iso(Date.now() - 3 * DAY - HOUR), cpu: 1.1, cpu_limit: 2, memory_bytes: 951 * MIB, memory_limit_bytes: 1024 * MIB, busy: 11, heap_bytes: 702 * MIB, goroutines: 1384 },
  { name: "mcp-data-platform-6c9f7d8b5-hh4rn", state: "restarted", version: "v1.200.0", started_at: iso(Date.now() - 6 * MINUTE), cpu: 0.1, memory_bytes: 160 * MIB, busy: 0, heap_bytes: 61 * MIB, goroutines: 210 },
];

export function mockHealth(at: string): Health {
  const { from, to, step } = mockSpan(at);
  const long = (to - from) / DAY;
  const up = iso(Date.now() - 3 * DAY);
  return {
    from: iso(from), to: iso(to), step, metrics: "on", copies: COPIES,
    systems: [
      { name: "database", state: "answers", since: up }, { name: "query", state: "answers", since: up }, { name: "object_storage", state: "not_answering", since: iso(Date.now() - 32 * MINUTE) },
      { name: "idp", state: "answers", since: up }, { name: "renderer", state: "not_set_up" },
    ],
    sites: {
      recording: true,
      copies: COPIES.map((c, i) => ({ name: c.name, requests: Math.round([4210, 3980, 12][i]! * Math.min(long, 3)), server_errors: [0, 14, 0][i]!, half_ms: [31, 212, 28][i]!, p95_ms: [140, 1900, 90][i]!, p99_ms: [320, 4100, 120][i]!, slow: i === 1 })),
      earlier: { name: "", requests: Math.round(9120 * Math.min(long, 7)), server_errors: 3, half_ms: 34, p95_ms: 150, p99_ms: 330, slow: false },
    },
  };
}

/** Nothing for a copy that is not there. */
export function mockCopyHistory(name: string, at: string): CopyHistory | undefined {
  const copy = COPIES.find((c) => c.name === name);
  if (!copy) return undefined;
  const { step, starts } = mockSpan(at);
  const began = Date.parse(copy.started_at);
  return {
    name, step,
    steps: starts.map((t) => (t + STEPS[step] < began ? { at: iso(t) } : { at: iso(t), cpu: copy.cpu! * (0.6 + 0.6 * chance(name, "cpu", t)), memory_bytes: copy.memory_bytes! * (0.85 + 0.15 * chance(name, "memory", t)) })),
  };
}
