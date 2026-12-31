import { http, HttpResponse } from "msw";

import type { AccessRequest, AccessRequestPage } from "@/api/portal/hooks/accessRequests";
import type { NotificationItem } from "@/api/portal/hooks/notifications";
import type { WaitingEntry, WaitsOn } from "@/api/portal/hooks/waiting";
import { isByHand } from "@/lib/waiting";
import { mockAssets } from "../data/assets";
import { mockCollections } from "../data/collections";
import { ME, type MockThread } from "../data/feedback";
import { holders } from "../data/holders";
import { mockAccessRequests, mockNotifications, mockPortalRequests } from "../data/inbox";
import { mockList, type MockList } from "../serverList";
import { mockWaitingRequests, waitsOn } from "./approvals";
import { mockUndo } from "./shared";
import { mockConversations, waitingConversationOf } from "./threads";

// The Inbox: what waits for the reader, requests for access from both sides,
// and notifications.

const BASE = "/api/v1/portal";
const DAY = 86_400_000;
const HOLDER = `${BASE}/waiting/:kind/:id/holder`;
const DECIDERS = [{ email: ME, name: "Sarah Chen" }, { email: "marcus.johnson@example.com", name: "Marcus Johnson" }, { email: "lisa.chang@example.com", name: "Lisa Chang" }, { email: "jennifer.martinez@example.com", name: "Jennifer Martinez" }];

const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const administers = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const now = () => new Date().toISOString();

let notices: NotificationItem[] = mockNotifications();
const waitsForMe: AccessRequest[] = [...mockAccessRequests, ...mockPortalRequests];
const askedByMe: AccessRequest[] = [];

const forMe = () => waitsForMe.filter((r) => r.status === "pending" && (administers() || r.target_type !== "portal" && r.target_type !== "section"));

const onThread = (kind: string, t: MockThread) => ({
  kind, id: t.id, title: t.title ?? waitingConversationOf(t).said?.split("\n")[0] ?? "", about: { type: t.about.type, id: t.about.id ?? "", title: t.about.name },
  since: t.updated_at, link: `/portal/feedback#thread-${t.id}`, record: t, conversation: waitingConversationOf(t),
});

function askTitle(r: AccessRequest) {
  if (r.target_type === "portal") return `${r.requester_email} asks for more access`;
  if (r.target_type === "section") return `${r.requester_email} asks for access to ${r.target_name}`;
  return `${r.requester_email} asks to open ${r.target_name}`;
}

/** Everything the reader may answer, the newest first, with who it waits on. */
function waiting() {
  const threads = mockConversations();
  const mentions = notices.filter((n) => n.category === "mention" && n.unread);
  const entries = [
    ...mockWaitingRequests().map((r) => ({
      kind: "approval", id: r.id, title: r.asks, asked_by: r.requested_by, since: r.created_at, link: `/portal/approvals/${r.id}`, waits_on: waitsOn(r),
      record: { ...r.request, asks: r.asks, type: r.type, facts: r.facts, words: r.words },
    })),
    ...forMe().map((r) => ({
      kind: "access_request", id: r.id, title: askTitle(r), asked_by: r.requester_email, about: { type: r.target_type, id: r.target_id, title: r.target_name }, since: r.created_at,
      link: r.target_type === "portal" || r.target_type === "section" ? `/portal/admin/users/${encodeURIComponent(r.requester_email)}` : `/portal/${r.target_type}s/${r.target_id}`, record: r,
      waits_on: holders.get(r.id) ?? (r.owner_email ? { people: [ME], why: "owner", owned: r.target_type } : { people: [], why: "queue", queue: "administrators" }),
    })),
    ...threads.filter((t) => t.status === "open" && t.requires_resolution && t.about.type !== "standalone").map((t) => ({ ...onThread("feedback", t), asked_by: t.author_email })),
    ...threads.filter((t) => t.validation_state === "pending").map((t) => onThread("validation", t)),
    ...mentions.flatMap((n) => {
      const t = threads.find((x) => x.id === n.thread_id);
      return t ? [{ ...onThread("mention", t), id: String(n.id), title: n.subject, asked_by: n.actor, since: n.received_at, record: n }] : [];
    }),
  ];
  return (entries as unknown as WaitingEntry[]).sort((a, b) => b.since.localeCompare(a.since));
}

const NO_REQUEST = "not found";
const waitsNow = (kind: string, id: string) => waiting().find((e) => e.kind === kind && e.id === id)?.waits_on;

/** Makes a request somebody's, or everybody's again. */
function holdNow(id: string, on: WaitsOn) {
  holders.set(id, on);
  return HttpResponse.json({ waits_on: on, changes: [], ...(on.why === "handed" && { notified: true }) });
}

/** Answers a request for access, or says who was faster. */
function answerAccess(id: string, change: Partial<AccessRequest>) {
  const r = waitsForMe.find((x) => x.id === id);
  if (!r) return problem(404, "access request not found");
  if (r.status !== "pending") return problem(409, `this request was already ${r.status}`, { outcome: r.status, decided_by: r.decided_by, decided_at: r.decided_at });
  const was = { ...r };
  Object.assign(r, change, { decided_by: ME, decided_at: now() });
  return HttpResponse.json({ ...r, undo: mockUndo(() => Object.assign(r, { permission: undefined, reason: undefined, decided_by: undefined, decided_at: undefined }, was)) });
}

const TYPES = { assets: "asset", collections: "collection", prompts: "prompt", resources: "resource" } as const;
const OWNER = "marcus.johnson@example.com";
const DECLINED: Partial<AccessRequest> = { status: "declined", reason: "It has the pay of the team in it. Ask me for the totals instead.", decided_by: OWNER, decided_at: new Date(Date.now() - DAY).toISOString() };

/** Things of other people that the reader cannot open: /assets/ast-closed, -declined, -limit and -left. */
const closed: Record<string, Partial<AccessRequestPage>> = {
  "ast-closed": { name: "Store plans for spring", owner_email: OWNER },
  "prompt-closed": { name: "Questions for a new supplier", owner_email: OWNER },
  "ast-declined": { name: "Pay by store", owner_email: OWNER, asked_today: 1, last: { ...asked("asset", "ast-declined"), ...DECLINED } },
  "ast-limit": { name: "Store plans for spring", owner_email: OWNER, asked_today: 3, can_ask: false },
  "res-restricted": { name: "Restricted notes.md", owner_email: OWNER },
  "res-closed": { name: "Plans for spring.pdf", owner_email: OWNER },
  ended: { name: "Budget for the opening.xlsx", owner_email: OWNER },
  "ast-left": { owner_email: "", owner_left: true },
};

function asked(target_type: AccessRequest["target_type"], target_id: string, more: Partial<AccessRequest> = {}): AccessRequest {
  return { id: `ar-mine-${askedByMe.length + 1}`, target_type, target_id, requester_email: ME, owner_email: OWNER, status: "pending", wanted: "viewer", created_at: now(), expires_at: new Date(Date.now() + 14 * DAY).toISOString(), ...more };
}

function askPage(type: AccessRequest["target_type"], id: string, base: Partial<AccessRequestPage>) {
  const mine = askedByMe.filter((r) => r.target_type === type && r.target_id === id);
  const pending = mine.find((r) => r.status === "pending");
  return HttpResponse.json({ has_access: false, can_edit: false, owner_email: "", asked_today: mine.length, can_ask: !pending, ...base, pending });
}

function send(type: AccessRequest["target_type"], id: string, more: Partial<AccessRequest>) {
  const made = asked(type, id, more);
  askedByMe.push(made);
  return HttpResponse.json(made, { status: 201 });
}

const NOTICES: MockList<NotificationItem> = {
  text: (n) => [n.subject, n.excerpt, n.actor, n.item_title],
  filters: { unread: (n) => (n.unread ? ["yes"] : []), category: (n) => [n.category] },
  times: { at: (n) => n.received_at },
  id: (n) => String(n.id),
};
const mark = (ids: number[], unread: boolean) => {
  const before = notices.filter((n) => ids.includes(n.id) && n.unread !== unread).length;
  notices = notices.map((n) => (ids.includes(n.id) ? { ...n, unread } : n));
  return HttpResponse.json({ marked: before });
};

export const inboxHandlers = [
  http.get(`${BASE}/waiting`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const chosen = asked.getAll("kind").filter(Boolean);
    // One kind leaves the numbers of the others, several do not.
    const read = waiting();
    const all = read.filter((e) => (chosen.length < 2 || chosen.includes(e.kind)) && (!e.waits_on || e.waits_on.people.includes(ME)));
    const kinds: Record<string, number> = {};
    for (const e of all) kinds[e.kind] = (kinds[e.kind] ?? 0) + 1;
    const [limit, offset] = [Number(asked.get("limit") ?? 50), Number(asked.get("offset") ?? 0)];
    const shown = (e: WaitingEntry) => chosen.length === 0 || chosen.includes(e.kind);
    const of = all.filter(shown);
    const queued = read.filter((e) => e.waits_on?.queue && !e.waits_on.people.includes(ME) && shown(e));
    const queues = queued.length > 0 ? [{ name: "administrators", total: queued.length, data: queued.slice(0, limit) }] : [];
    return HttpResponse.json({ data: of.slice(offset, offset + limit), total: all.length, kinds, queues, unavailable: [], limit, offset });
  }),

  http.get(HOLDER, ({ params }) => {
    const on = waitsNow(String(params.kind), String(params.id));
    return on ? HttpResponse.json({ waits_on: on, changes: [] }) : problem(404, NO_REQUEST);
  }),
  http.get(`${HOLDER}/people`, () => HttpResponse.json({ people: DECIDERS })),
  http.post(`${HOLDER}/remind`, ({ params }) => {
    const id = String(params.id);
    const on = waitsNow(String(params.kind), id);
    if (!on) return problem(404, NO_REQUEST);
    if (on.people.length === 0) return problem(409, "This request waits on nobody by name");
    if (on.reminded_at) return problem(429, `${on.people[0]} was reminded in the last 24 hours`);
    holders.set(id, { ...on, reminded_at: now() });
    return HttpResponse.json({ people: on.people, again_at: new Date(Date.now() + DAY).toISOString() });
  }),
  http.post(HOLDER, async ({ params, request }) => {
    const { person = ME, held_by } = (await request.json()) as { person?: string; held_by?: string };
    const on = waitsNow(String(params.kind), String(params.id));
    if (!on) return problem(404, NO_REQUEST);
    const has = isByHand(on) ? on.people[0] : undefined;
    if (has !== held_by) return problem(409, has ? `${has} has this request` : "Nobody has this request any more");
    return holdNow(String(params.id), { people: [person], why: person === ME ? "taken" : "handed", queue: person === ME ? undefined : "administrators", by: ME, at: now() });
  }),
  http.delete(HOLDER, ({ params }) => holdNow(String(params.id), { people: [], why: "queue", queue: "administrators" })),

  http.get(`${BASE}/access-requests`, ({ request }) => {
    const target = new URL(request.url).searchParams.get("target_id");
    const requests = forMe().filter((r) => !target || r.target_id === target);
    return HttpResponse.json({ requests, total: requests.length });
  }),
  http.get(`${BASE}/access-requests/portal`, ({ request }) => {
    const section = new URL(request.url).searchParams.get("section") ?? "";
    return askPage(section ? "section" : "portal", section, { name: section });
  }),
  http.post(`${BASE}/access-requests/portal`, async ({ request }) => {
    const { section = "", message } = (await request.json()) as { section?: string; message?: string };
    if (!section && !message) return problem(400, "say what you need, and for what");
    return send(section ? "section" : "portal", section, { message, wanted: "more", owner_email: "" });
  }),
  http.post(`${BASE}/access-requests/:id/approve`, async ({ params, request }) => {
    const { permission } = (await request.json().catch(() => ({}))) as { permission?: string };
    return answerAccess(String(params.id), { status: "approved", permission });
  }),
  http.post(`${BASE}/access-requests/:id/decline`, async ({ params, request }) => {
    const { reason } = (await request.json().catch(() => ({}))) as { reason?: string };
    return answerAccess(String(params.id), { status: "declined", reason });
  }),
  http.delete(`${BASE}/access-requests/:id`, ({ params }) => {
    const r = askedByMe.find((x) => x.id === params.id);
    if (!r) return problem(404, "access request not found");
    r.status = "withdrawn";
    return HttpResponse.json({ ...r, undo: mockUndo(() => { r.status = "pending"; }) });
  }),
  ...(["assets", "collections", "prompts", "resources"] as const).flatMap((kind) => [
    http.get(`${BASE}/${kind}/:id/access-request`, ({ params }) => {
      const id = String(params.id);
      if (closed[id]) return askPage(TYPES[kind], id, closed[id]);
      const known = (kind === "assets" && mockAssets.some((a) => a.id === id)) || (kind === "collections" && mockCollections.some((c) => c.id === id));
      return known ? HttpResponse.json({ has_access: true, owner_email: "alice@example.com" }) : problem(404, "not found");
    }),
    http.post(`${BASE}/${kind}/:id/access-requests`, async ({ params, request }) => send(TYPES[kind], String(params.id), (await request.json()) as Partial<AccessRequest>)),
  ]),

  http.get(`${BASE}/notifications/list`, ({ request }) => mockList(request, notices, NOTICES, { retention_days: 90 })),
  http.get(`${BASE}/notifications/unread-count`, () => HttpResponse.json({ unread: notices.filter((n) => n.unread).length })),
  http.post(`${BASE}/notifications/read`, async ({ request }) => {
    const { ids, item_id } = (await request.json()) as { ids?: number[]; item_id?: string };
    return mark(item_id ? notices.filter((n) => n.item_id === item_id).map((n) => n.id) : (ids ?? []), false);
  }),
  http.post(`${BASE}/notifications/unread`, async ({ request }) => mark(((await request.json()) as { ids: number[] }).ids, true)),
  http.post(`${BASE}/notifications/read-all`, () => {
    const ids = notices.filter((n) => n.unread).map((n) => n.id);
    mark(ids, false);
    return HttpResponse.json({ marked: ids.length, undo: mockUndo(() => mark(ids, true)) });
  }),
];
