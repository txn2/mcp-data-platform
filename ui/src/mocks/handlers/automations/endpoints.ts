import { http, HttpResponse } from "msw";

import type { Access, Candidate, Endpoint, EndpointNumbers, EndpointSettings, OneFailure } from "@/api/automations/endpoints";
import { automations, findAutomation, type MockHandler } from "../../data/automations/store";
import { ago } from "../../data/projectStore";
import { mockList, type MockList } from "../../serverList";
import { ADMIN, PORTAL, problem } from "./shared";

// The addresses where automations answer (#3403), and the page of one (#3404).

type Kept = [access: Access, methods: string[], requests: number, failed: number, refused: number, most: number, lastMinutes: number];

const KEPT: Record<string, Kept> = {
  "au-hours-h1": ["bot_check", ["GET", "POST"], 212, 0, 31, 420, 3],
  "au-late-h3": ["authenticated", ["GET"], 0, 0, 4, 0, 0],
  "au-questions-h1": ["public", ["POST"], 1840, 92, 210, 2100, 1],
  "au-status-h1": ["public", ["GET"], 18_400, 12, 340, 180, 1],
  "au-balance-h1": ["application", ["GET"], 5210, 0, 0, 95, 2],
  "au-label-h1": ["authenticated", ["POST"], 64, 64, 0, 9800, 40],
  "au-swap-h1": ["application", ["GET", "POST", "DELETE"], 388, 1, 2, 640, 11],
  "au-levels-h1": ["authenticated", ["GET"], 960, 0, 12, 240, 4],
  "au-oldshop-h1": ["public", ["GET"], 0, 0, 1210, 0, 0],
};
const USUAL: Kept = ["authenticated", ["GET", "POST"], 41, 0, 0, 310, 90];

export const limits = (h: MockHandler): EndpointSettings => {
  const [access, methods] = KEPT[h.id] ?? USUAL;
  return {
    name: String(h.settings.name),
    methods,
    auth_mode: access === "bot_check" ? "public" : access,
    bot_check: access === "bot_check" ? "store-website" : undefined,
    callers: access === "authenticated" ? ["persona:data-engineer", "api_key:warehouse-sync"] : [],
    allowed_origins: ["https://shop.example.com"],
    rate_limit: 600,
    caller_rate_limit: 120,
    ip_rate_limit: access === "public" ? 30 : 0,
    max_body_bytes: 1_048_576,
    max_memory_bytes: 67_108_864,
    timeout_seconds: 10,
    response_mode: "api",
    ...h.settings,
  };
};

function rowOf(h: MockHandler, days: number): Endpoint {
  const a = findAutomation(h.automation)!;
  const [access, , requests, failed, refused, most, last] = KEPT[h.id] ?? USUAL;
  const set = limits(h);
  return {
    id: h.id,
    name: set.name,
    url: `https://portal.example.com/endpoints/${set.name}`,
    form: h.type === "form",
    automation: { id: a.id, name: a.code, display_name: a.name, owner: a.owner },
    enabled: h.enabled && !a.off,
    access: (h.settings.access as Access) ?? access,
    bot_check: set.bot_check,
    callers: set.callers,
    methods: set.methods,
    requests: requests * days,
    failed: failed * days,
    mistakes: Math.round(requests * 0.03) * days,
    refused: refused * days,
    ...(requests && { half_ms: Math.round(most / 3), most_ms: most, last_at: ago(last) }),
  };
}

const answering = () => automations.flatMap((a) => a.handlers.filter((h) => h.type === "endpoint" || h.type === "form"));
const daysOf = (request: Request) => (new URL(request.url).searchParams.get("at") === "7d" ? 7 : 1);

const share = (e: Endpoint) => [e.refused ? "refused" : undefined, e.requests === 0 ? "none" : e.failed === 0 ? "none_failed" : e.failed === e.requests ? "all_failed" : "some_failed"].filter(Boolean);

const LIST: MockList<Endpoint> = {
  text: (e) => [e.name, e.automation.display_name, e.automation.owner],
  filters: {
    show: (e) => [e.access === "public" ? "public" : undefined, e.failed ? "failures" : undefined, e.enabled ? undefined : "off"].filter(Boolean),
    access: (e) => [e.access],
    state: (e) => [e.enabled ? "on" : "off"],
    requests: share,
    method: (e) => e.methods,
    owner: (e) => [e.automation.owner],
  },
  sorts: {
    name: (a, b) => a.name.localeCompare(b.name),
    access: (a, b) => a.access.localeCompare(b.access),
    requests: (a, b) => a.requests - b.requests,
    failed: (a, b) => a.failed - b.failed,
    refused: (a, b) => a.refused - b.refused,
    automation: (a, b) => a.automation.display_name.localeCompare(b.automation.display_name),
    state: (a, b) => Number(b.enabled) - Number(a.enabled),
    most_ms: (a, b) => (a.most_ms ?? 0) - (b.most_ms ?? 0),
    last: (a, b) => (a.last_at ?? "").localeCompare(b.last_at ?? ""),
    owner: (a, b) => a.automation.owner.localeCompare(b.automation.owner),
  },
  order: (a, b) => a.name.localeCompare(b.name),
};

const TRACE = (line: number, message: string) => `Traceback (most recent call last):\n  customer-questions:${line}:13: in handle\n  customer-questions:9:20: in read\nError in fail: fail: ${message}`;

function numbersOf(h: MockHandler, days: number): EndpointNumbers {
  const e = rowOf(h, days);
  const hours = days === 1;
  const count = hours ? 24 : 7;
  const length = (hours ? 1 : 24) * 3_600_000;
  const end = Math.ceil(Date.now() / 3_600_000) * 3_600_000;
  const part = (n: number, i: number) => Math.round((n / count) * (0.4 + ((i * 7) % 5) * 0.3));
  const traffic = { requests: e.requests, failed: e.failed, mistakes: e.mistakes, refused: e.refused, half_ms: e.half_ms, most_ms: e.most_ms, last_at: e.last_at };
  return {
    from: new Date(end - count * length).toISOString(),
    to: new Date().toISOString(),
    step: hours ? "hour" : "day",
    endpoint: e,
    settings: limits(h),
    version: 8,
    saved_at: ago(700),
    now: traffic,
    before: { requests: Math.round(e.requests * 0.8), failed: Math.round(e.failed * 1.4), mistakes: e.mistakes, refused: Math.round(e.refused * 0.5), half_ms: e.half_ms, most_ms: e.most_ms && e.most_ms - 40 },
    steps: Array.from({ length: count }, (_, i) => ({ start: new Date(end - (count - i) * length).toISOString(), answered: part(e.requests - e.failed - e.mistakes, i), mistakes: part(e.mistakes, i), failed: part(e.failed, i), refused: part(e.refused, i) })),
    refusals: e.refused ? [{ reason: "ip_rate_limit", count: Math.ceil(e.refused * 0.6), limit: 30 }, { reason: "bot_check", count: Math.floor(e.refused * 0.3) }, { reason: "body_limit", count: 1, limit: 1_048_576 }] : [],
    callers: e.requests ? (e.access === "public" || e.access === "bot_check" ? [{ caller: "anonymous", requests: e.requests }] : [{ caller: "api_key:warehouse-sync", requests: Math.round(e.requests * 0.9) }, { caller: "priya.patel@example.com", requests: Math.round(e.requests * 0.1) }]) : [],
    failures: e.failed
      ? [
          { message: "the field “email” is missing in the request", line: 18, text: TRACE(18, "the field “email” is missing in the request"), count: Math.ceil(e.failed * 0.7), first_at: ago(3000), last_at: ago(12), version: 8, methods: e.methods, status: 500, times: [ago(12), ago(60), ago(170), ago(900)] },
          { message: "the connection “store-db” did not answer within 5 seconds", line: 31, text: TRACE(31, "the connection “store-db” did not answer within 5 seconds"), count: Math.floor(e.failed * 0.3), first_at: ago(8000), last_at: ago(2900), version: 7, methods: e.methods, status: 502, times: [ago(2900), ago(4100)] },
        ]
      : [],
    failure_kinds: e.failed ? 2 : 0,
  };
}

const failuresOf = (h: MockHandler): OneFailure[] =>
  numbersOf(h, 7).failures.flatMap((f, n) => (f.times ?? []).map((at, i) => ({ id: `fail-${n}-${i}`, created_at: at, method: f.methods![0]!, status: f.status!, error: f.text!, version: f.version, duration_ms: 90 + i * 40 })));

const candidates = (): Candidate[] =>
  automations
    .filter((a) => !a.library && !a.off)
    .map((a) => {
      const own = a.handlers.filter((h) => h.type === "endpoint" || h.type === "form").length;
      const can = own > 0 || a.id === "script-004";
      return { id: a.id, name: a.code, display_name: a.name, owner: a.owner, can_answer: can, reason: can ? undefined : "Its code cannot answer requests", form: a.handlers.some((h) => h.type === "form"), endpoints: own };
    })
    .sort((a, b) => Number(b.can_answer) - Number(a.can_answer) || a.display_name.localeCompare(b.display_name));

const byName = (name: unknown) => answering().find((h) => limits(h).name === String(name));

export const endpointListHandlers = [
  http.get(`${ADMIN}/script-endpoints/list`, ({ request }) => {
    const url = new URL(request.url);
    const days = daysOf(request);
    return mockList(new Request(url), answering().map((h) => rowOf(h, days)), LIST);
  }),
  http.get(`${ADMIN}/script-endpoints/automations`, ({ request }) => mockList(request, candidates(), { text: (c: Candidate) => [c.display_name, c.name] })),
  http.get(`${ADMIN}/script-endpoints/:name/numbers`, ({ params, request }) => {
    const h = byName(params.name);
    return h ? HttpResponse.json(numbersOf(h, daysOf(request))) : problem(404, "This endpoint does not exist.");
  }),
  http.get(`${ADMIN}/endpoints/:name`, ({ params }) => {
    const h = byName(params.name);
    return h ? HttpResponse.json({ id: h.id, name: limits(h).name, failures: failuresOf(h) }) : undefined;
  }),
  http.get(`${PORTAL}/endpoints/name-available`, ({ request }) => {
    const name = new URL(request.url).searchParams.get("name") ?? "";
    return HttpResponse.json(byName(name) ? { available: false, name, reason: "Another endpoint has this address. Choose another name." } : { available: true, name });
  }),
];

