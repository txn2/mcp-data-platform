import { http, HttpResponse } from "msw";

import type { ApprovalKind, ApprovalRequest } from "@/api/portal/hooks/approvals";
import type { WaitsOn } from "@/api/portal/hooks/waiting";
import type { RequestAnswer, RequestPage, RequestPart, RequestRow } from "@/api/portal/hooks/requests";
import { ended, mockRecentCalls, mockRequests, mockVersionSource, outcomeOf, requestTypes, type MockRequest } from "../data/approvals";
import { ME } from "../data/feedback";
import { fileApprovalStates } from "../data/fileVersions";
import { holders } from "../data/holders";
import { mockPlanCall } from "../data/plans";
import { mockDirectoryUsers } from "../data/users";
import { mockList, mockPlace, type MockList } from "../serverList";

// Approvals (#3331, #3332), and a form's preview. A request that is filed or
// decided stays so until the page is loaded again.

const PORTAL = "/api/v1/portal";
const BASE = `${PORTAL}/approvals`;
const DAY = 86_400_000;

let requests: MockRequest[] = mockRequests();

const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const missing = () => problem(404, "This request does not exist, or another person has to decide it.");
const administers = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const names = (email = "") => {
  const u = mockDirectoryUsers.find((x) => x.email === email);
  return u ? `${u.first_name} ${u.last_name}` : email;
};

const decides = (r: MockRequest) => r.status === "pending" && (administers() || (r.request.approvers ?? []).includes(ME));
const sees = (r: MockRequest) => administers() || r.requested_by === ME || (r.request.approvers ?? []).includes(ME);
const withdraws = (r: MockRequest) => r.status === "pending" && r.requested_by === ME && (r.type === "plan" || r.type === "file");
/** Sites and applications of the reader. */
const OWNED: Record<string, string> = { marketing: "site", shop: "application" };

/** Who a request that waits is waiting on, by the server's rule (#3600). */
export function waitsOn(r: MockRequest): WaitsOn | undefined {
  if (r.status !== "pending") return undefined;
  const held = holders.get(r.id);
  if (held) return held;
  const people = (r.request.approvers ?? []).filter((a) => a.includes("@"));
  if (people.length > 0) return { people, why: "named" };
  if (!administers()) return { people: [], why: "queue", queue: "administrators" };
  if (r.requested_by === ME) return { people: [ME], why: "asked" };
  const owned = OWNED[r.request.site_name ?? r.request.application_name ?? ""];
  return owned ? { people: [ME], why: "owner", owned } : { people: [], why: "queue", queue: "administrators" };
}

const inPart: Record<RequestPart, (r: MockRequest) => boolean> = { decide: decides, asked: (r) => r.requested_by === ME, all: sees };

const text = (a = "", b = "") => a.localeCompare(b);
const listOf = (part: RequestPart): MockList<MockRequest> => ({
  text: (r) => [r.asks, r.reason, r.requested_by, names(r.requested_by), r.decided_by, names(r.decided_by), r.id],
  filters: {
    type: (r) => [r.type],
    status: (r) => [r.status],
    by: (r) => [r.requested_by],
    decided_by: (r) => [r.decided_by ?? (r.status === "pending" ? "not_yet" : "nobody")],
    agent: (r) => (r.by_agent ? ["yes"] : []),
  },
  times: { at: (r) => r.created_at, closed: (r) => r.closed_at },
  labels: { type: (v) => requestTypes.find((t) => t.type === v)!.label },
  sorts: {
    name: (a, b) => text(a.asks, b.asks),
    at: (a, b) => text(a.created_at, b.created_at),
    ends: (a, b) => text(a.expires_at ?? "9", b.expires_at ?? "9"),
    closed: (a, b) => text(a.closed_at, b.closed_at),
    by: (a, b) => text(names(a.requested_by), names(b.requested_by)),
    decided_by: (a, b) => text(names(a.decided_by), names(b.decided_by)),
    status: (a, b) => text(a.status, b.status),
    type: (a, b) => text(a.type, b.type),
  },
  order: part === "decide" ? (a, b) => text(a.expires_at ?? "9", b.expires_at ?? "9") : (a, b) => text(b.created_at, a.created_at),
});

const rowOf = ({ id, type, asks, reason, status, requested_by, by_agent, created_at, expires_at, closed_at, decided_by, ...r }: MockRequest): RequestRow =>
  ({ id, type, asks, reason, status, requested_by, by_agent, created_at, expires_at, closed_at, decided_by, can_decide: decides({ ...r, id, status } as MockRequest), can_withdraw: withdraws({ ...r, id, type, status, requested_by } as MockRequest), waits_on: waitsOn({ ...r, id, status, requested_by } as MockRequest) });

/** What waits that the reader may decide. */
export const mockWaitingRequests = (): MockRequest[] => requests.filter(decides);

const pageOf = (r: MockRequest): RequestPage =>
  ({ ...r, ...rowOf(r), queue: mockPlace(new Request("http://mock/"), requests.filter(decides), listOf("decide"), r.id) });

const waits = (n: number): Date => new Date(Date.now() + n);

/** Decides, takes back, or says who was faster. */
function answer(id: string, { answer: a, note, calls, until }: Omit<RequestAnswer, "id">) {
  const r = requests.find((x) => x.id === id);
  if (!r || !sees(r)) return missing();
  const did = { approved: "approved", denied: "declined", withdrawn: "taken back", expired: "ended", pending: "" }[r.status];
  if (r.status !== "pending") return problem(409, `This request was already ${did}.`, { decided_status: r.status, decided_by: r.decided_by, decided_at: r.closed_at, note: r.request.decision_comment });
  if (a === "approve" && r.words.blocked) return problem(422, "The connection has been deleted. There is nothing left to approve, so the request can only be declined.");
  if (a === "decline" && !note?.trim()) return problem(422, "Enter a reason.");
  const status = { approve: "approved", decline: "denied", withdraw: "withdrawn" } as const;
  const request: ApprovalRequest = r.type === "call" && a === "approve"
    ? { ...r.request, calls_approved: calls ?? r.request.calls_asked, calls_used: 0, until: until ?? waits(DAY).toISOString() }
    : r.request;
  const next = ended({ ...r, request }, { status: status[a], by: ME, hours: 0, note, outcome: outcomeOf({ ...r, request }, status[a], ME) });
  requests = requests.map((x) => (x.id === id ? next : x));
  return HttpResponse.json(pageOf(next));
}

// kindOf is the type a request is listed under by the older list.
function kindOf(r: ApprovalRequest): ApprovalKind {
  if (r.subject_kind === "file_version") return "file";
  if (r.purpose === "call_handler") return "handler_version";
  if (r.purpose === "form_public") return "form";
  return r.kind ?? "site";
}

/** Notes that an administrator approved a version of a form with a save. false when it was approved already. */
export function approveForm(script: string, version: number): boolean {
  const own = requests.map((r) => r.request).filter((r) => r.purpose === "form_public" && r.script_id === script && r.status === "approved");
  if (own.some((r) => r.version! >= version)) return false;
  const like = requests.find((r) => r.type === "form")!;
  const id = `apr_new_${requests.length + 1}`;
  requests = [ended({ ...like, id, requested_by: ME, request: { ...like.request, id, script_id: script, version, status: "approved", created_at: new Date().toISOString() } }, { status: "approved", by: ME, hours: 0, outcome: "" }), ...requests];
  return true;
}

export const approvalHandlers = [
  http.get(`${BASE}/list`, ({ request }) => {
    const part = (new URL(request.url).searchParams.get("part") ?? "decide") as RequestPart;
    const count = (p: RequestPart) => ({ all: requests.filter(inPart[p]).length, total: requests.filter(inPart[p]).filter((r) => searched(request, r)).length });
    return mockList(request, requests.filter(inPart[part]), { ...listOf(part), id: (r) => r.id }, { parts: { decide: count("decide"), asked: count("asked"), all: count("all") }, types: requestTypes });
  }),
  http.get(`${BASE}/:id/page`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id && sees(x));
    return r ? HttpResponse.json(pageOf(r)) : missing();
  }),
  http.post(`${BASE}/:id/approve`, async ({ params, request }) => answer(String(params.id), { answer: "approve", ...((await request.json()) as object) })),
  http.post(`${BASE}/:id/decline`, async ({ params, request }) => answer(String(params.id), { answer: "decline", note: ((await request.json()) as { reason?: string }).reason })),
  http.post(`${BASE}/:id/withdraw`, ({ params }) => answer(String(params.id), { answer: "withdraw" })),
  http.post(`${PORTAL}/sites/:site/requests/:id/carry-out`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id);
    if (!r) return missing();
    requests = requests.map((x) => (x === r ? { ...r, facts: { ...r.facts, done: true, done_at: new Date().toISOString() }, words: { ...r.words, outcome: "It was done." } } : x));
    return HttpResponse.json({ status: "ok" });
  }),

  // The requests of one script, one site or one file, on their own pages.
  http.get(BASE, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const [status, script, kind, site] = ["status", "script_id", "kind", "site"].map((k) => asked.get(k));
    const [page, perPage] = [Number(asked.get("page") ?? 1), Number(asked.get("per_page") ?? 100)];
    const out = requests.map((r) => r.request).filter((r) => (!status || r.status === status) && (!script || r.script_id === script) && (!kind || kindOf(r) === kind) && (!site || r.site_name === site));
    const shown = out.slice((page - 1) * perPage, page * perPage);
    return HttpResponse.json({ requests: shown, count: shown.length, total: out.length, page, per_page: perPage });
  }),
  http.post(BASE, async ({ request }) => {
    const body = (await request.json()) as { script?: string; version?: number; reason?: string };
    if (!body.script) return problem(422, "name the script: its id, or the name of one of your scripts");
    const like = requests.find((r) => r.type === "form")!;
    const id = `apr_new_${requests.length + 1}`;
    const made: MockRequest = { ...like, id, requested_by: ME, reason: body.reason, created_at: new Date().toISOString(), request: { ...like.request, id, script_id: body.script, version: body.version || 3, requester_email: ME, reason: body.reason, created_at: new Date().toISOString() } };
    requests = [made, ...requests];
    return HttpResponse.json(made.request);
  }),
  http.get(`${BASE}/files`, ({ request }) => {
    const reference = new URL(request.url).searchParams.get("reference") ?? "";
    return HttpResponse.json({ versions: fileApprovalStates(requests.map((r) => r.request), reference) });
  }),
  http.get(`${BASE}/:id`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id);
    return r ? HttpResponse.json(r.request) : missing();
  }),
  http.post(`${BASE}/:id/decide`, async ({ params, request }) => {
    const body = (await request.json()) as { decision: string; comment?: string; calls?: number; until?: string };
    const a: RequestAnswer["answer"] = body.decision === "approve" || body.decision === "withdraw" ? body.decision : "decline";
    const told = answer(String(params.id), { ...body, answer: a, note: body.comment || (a === "decline" ? "Declined" : undefined) });
    return told.ok ? HttpResponse.json(((await told.json()) as unknown as RequestPage).request) : told;
  }),
  http.get(`${BASE}/:id/plan/:n`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id)?.request;
    if (!r) return missing();
    if (r.status !== "pending" || !r.plan?.kept) return problem(410, "the plan's recorded calls are not kept");
    const call = mockPlanCall(r, Number(params.n));
    return call ? HttpResponse.json(call) : problem(404, "the plan records no such call");
  }),
  http.get(`${BASE}/:id/calls`, ({ params }) => HttpResponse.json({ data: mockRecentCalls[String(params.id)] ?? [] })),

  // The code of a version, and the files of a release, that a request is about.
  http.get(`${PORTAL}/scripts/:id/versions/:version`, ({ params }) => {
    const version = Number(params.version);
    const source = mockVersionSource(String(params.id), version);
    return source ? HttpResponse.json({ version, source, saved_at: waits(-version * DAY).toISOString(), saved_by: ME }) : problem(404, "This version does not exist.");
  }),
  http.post(`${PORTAL}/scripts/:id/form-preview`, () =>
    HttpResponse.json({ id: "fp0123", url: "/forms/_preview/fp0123", expires_at: waits(30 * 60_000).toISOString() }),
  ),
];

/** Whether the search of a request finds a row, for the numbers of the other tabs. */
function searched(request: Request, r: MockRequest): boolean {
  const words = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
  const all = listOf("all").text(r).join("\n").toLowerCase();
  return words.every((w) => all.includes(w));
}
