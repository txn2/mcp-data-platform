import { delay, http, HttpResponse } from "msw";
import type { Thread, ThreadEvent, ThreadWithMeta } from "@/api/portal/types";

// The feedback the gallery shows, answered as the server would, so that a
// thread can be read, answered, closed and deleted there. Each item it serves
// is one state of the panel.

const BASE = "/api/v1/portal";
export const ME = "priya.shah@example.com";
export const NAMES: Record<string, string> = {
  [ME]: "Priya Shah",
  "marcus.webb@example.com": "Marcus Webb",
  "lena.fischer@example.com": "Lena Fischer",
  "lena.abara@example.com": "Lena Abara",
  "sam.ortiz@example.com": "Sam Ortiz",
  "alex.rivera@example.com": "Alex Rivera",
};
const [MARCUS, LENA, SAM, ALEX] = ["marcus.webb", "lena.fischer", "sam.ortiz", "alex.rivera"].map((n) => `${n}@example.com`) as [string, string, string, string];

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const HOUR = 60;
const DAY = 24 * HOUR;

type Line = Omit<Partial<ThreadEvent>, "created_at"> & { who: string; ago: number };
type Start = Partial<Thread> & Pick<Thread, "id" | "kind"> & { lines: Line[] };

const events: Record<string, ThreadEvent[]> = {};
const threads: Thread[] = [];

function start({ lines, ...rest }: Start) {
  const first = lines[0]!;
  events[rest.id] = lines.map(({ who, ago: minutes, ...e }, i) => ({ id: `${rest.id}-${i}`, thread_id: rest.id, event_type: "comment", author_id: who, author_email: who, created_at: ago(minutes), ...e }));
  threads.push({
    target_type: "asset", asset_id: "g-full", author_id: first.who, author_email: first.who, status: "open", requires_resolution: false,
    validation_state: "none", visibility: "internal", created_at: ago(first.ago), updated_at: ago(first.ago), permissions: { change_status: true, request_validation: false }, ...rest,
  } as Thread);
}

export const QUOTES = [
  "Sales were 4.2% higher than the week before, led by the North region.",
  "Returns rose in eleven stores. Most came from one product line.",
  "Three stores were closed for part of the week, and are listed at the end.",
];
const about = (exact: string) => ({ type: "text_quote" as const, exact });

start({ id: "g1", kind: "question", requires_resolution: true, anchor: about(QUOTES[1]!), lines: [{ who: MARCUS, ago: 42, body: "Which product line is this? The North managers will ask on Monday." }] });
start({
  id: "g2", kind: "correction", status: "acknowledged", requires_resolution: true, anchor: about(QUOTES[0]!), permissions: { change_status: true, request_validation: true } as Thread["permissions"],
  lines: [
    { who: LENA, ago: 3 * HOUR, body: "The North region was **3.9%**, not 4.2%. See [How we count a sale](/portal/knowledge)." },
    { who: ME, ago: 2 * HOUR, body: "You are right, @lena.fischer(example.com). I am checking the other regions too.", metadata: { mentions: [LENA] }, edited_at: ago(110) },
    { who: ME, ago: 2 * HOUR - 1, event_type: "status_change", metadata: { old_status: "open", new_status: "acknowledged" } },
  ],
});
start({ id: "g3", kind: "suggestion", lines: [{ who: SAM, ago: DAY, body: "Could the closed stores have their own chart, @priya.shah(example.com)?" }] });
start({ id: "g4", kind: "comment", status: "answered", visibility: "shared", anchor: about("Exchanges are shown in the second table."), lines: [{ who: ALEX, ago: 3 * DAY, body: "Is this table still here? I cannot find it." }, { who: ME, ago: 2 * DAY, body: "It moved to the returns report." }] });
start({
  id: "g5", kind: "correction", status: "answered", validation_state: "pending", anchor: about(QUOTES[2]!),
  lines: [{ who: ME, ago: 5 * HOUR, body: "Two stores were closed, not three." }, { who: MARCUS, ago: HOUR, body: "Fixed in version 12." }, { who: MARCUS, ago: 59, event_type: "validation_request" }],
});
start({ id: "g6", kind: "rating", status: "resolved", lines: [{ who: SAM, ago: 9 * DAY, event_type: "rating", rating: 4, body: "Clear, and quick to read." }] });
start({ id: "g7", kind: "correction", status: "resolved", insight_id: "ins-1", lines: [{ who: LENA, ago: 12 * DAY, body: "North region returns in December are mostly from the footwear line." }, { who: ME, ago: 11 * DAY, event_type: "resolution", metadata: { new_status: "resolved" } }] });
const LONG = "regional-operations-and-store-support-reporting-for-all-districts";
start({
  id: "g8", kind: "question", asset_id: "g-long", requires_resolution: true, anchor: about(`${QUOTES[0]} ${QUOTES[1]} ${LONG}`),
  lines: Array.from({ length: 30 }, (_x, i) => ({ who: i % 3 ? `${LONG}@example.com` : ME, ago: 40 * HOUR - i * 45, body: i === 0 ? `Does ${LONG} count online returns, and since when? `.repeat(4) : `Reply number ${i}.` })),
});
for (let i = 0; i < 26; i++) start({ id: `gm${i}`, kind: i % 2 ? "comment" : "question", asset_id: "g-long", lines: [{ who: [MARCUS, LENA, SAM][i % 3]!, ago: 3 * DAY + i * 200, body: `Point ${i + 1} about the weekly report.` }] });

const withMeta = (t: Thread): ThreadWithMeta => {
  const said = (events[t.id] ?? []).filter((e) => ["comment", "rating", "approval", "rejection"].includes(e.event_type));
  return { ...t, first_message: said[0]?.body, event_count: said.length, last_event_at: said[said.length - 1]?.created_at ?? t.updated_at, last_event_type: "comment" } as ThreadWithMeta;
};
const missing = () => HttpResponse.json({ detail: "not found" }, { status: 404 });
const broken = () => HttpResponse.json({ detail: "The database did not answer." }, { status: 503 });
const mine = (id: unknown) => threads.find((t) => t.id === id);

function add(threadId: string, e: Partial<ThreadEvent>) {
  const event = { id: `${threadId}-${Date.now()}`, thread_id: threadId, event_type: "comment", author_id: ME, author_email: ME, created_at: new Date().toISOString(), ...e } as ThreadEvent;
  (events[threadId] ??= []).push(event);
  return event;
}

let refused = false;

/** Anything about an item or a thread that is not the gallery's goes on to the portal's own mocks. */
export const feedbackHandlers = [
  http.get(`${BASE}/users`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    if (!(q in NAMES)) return undefined;
    const [first_name, last_name] = NAMES[q]!.split(" ");
    return HttpResponse.json({ users: [{ email: q, first_name, last_name }] });
  }),
  http.get(`${BASE}/mention-candidates`, ({ request }) => {
    const params = new URL(request.url).searchParams;
    if (!params.get("target_id")?.startsWith("g-")) return undefined;
    const q = (params.get("q") ?? "").toLowerCase();
    const candidates = Object.entries(NAMES).filter(([email, name]) => email !== ALEX && `${email} ${name}`.toLowerCase().includes(q))
      .map(([email, name]) => ({ email, first_name: name.split(" ")[0], last_name: name.split(" ")[1], confirmed: email !== "lena.abara@example.com" }));
    return HttpResponse.json({ candidates });
  }),
  http.get(`${BASE}/threads`, async ({ request }) => {
    const id = new URL(request.url).searchParams.get("asset_id") ?? "";
    if (!id.startsWith("g-")) return undefined;
    if (id === "g-loads") await delay("infinite");
    if (id === "g-fails") return broken();
    const data = threads.filter((t) => t.asset_id === id).map(withMeta);
    return HttpResponse.json({ data, total: data.length, limit: 50, offset: 0 });
  }),
  http.get(`${BASE}/assets/:id/signoff`, ({ params }) => {
    const said: Record<string, object> = { "g-full": { signed_off: 2, stakeholders: 5 }, "g-empty": { signed_off: 0, stakeholders: 0 }, "g-read": { signed_off: 3, stakeholders: 3 } };
    return String(params.id).startsWith("g-") ? HttpResponse.json(said[String(params.id)] ?? { signed_off: 0, stakeholders: 0 }) : undefined;
  }),
  http.post(`${BASE}/threads`, async ({ request }) => {
    const body = (await request.clone().json()) as Record<string, unknown>;
    if (!String(body.asset_id).startsWith("g-")) return undefined;
    if (String(body.body).includes("fail") && !refused) {
      refused = true;
      return broken();
    }
    const id = `gn${threads.length}`;
    start({ ...(body as Partial<Thread>), id, kind: body.kind as Thread["kind"], lines: [{ who: ME, ago: 0, body: body.body as string, rating: body.rating as number | undefined }] });
    threads.unshift(threads.pop()!);
    return HttpResponse.json(threads[0], { status: 201 });
  }),
  http.get(`${BASE}/threads/:id/events`, async ({ params }) => {
    if (!mine(params.id)) return undefined;
    return HttpResponse.json({ data: [...events[params.id as string]!] });
  }),
  http.get(`${BASE}/threads/:id/chain`, ({ params }) => (mine(params.id) ? HttpResponse.json({ thread_id: params.id, insight_id: "ins-1", changesets: [{ id: "c1", target_urn: "urn:li:dataset:(urn:li:dataPlatform:trino,hive.sales.returns,PROD)", change_type: "description", created_at: ago(DAY), rolled_back: false }] }) : undefined)),
  http.get(`${BASE}/threads/:id`, ({ params }) => {
    const t = mine(params.id);
    if (t) return HttpResponse.json({ ...t });
    return String(params.id).startsWith("g-gone") ? missing() : undefined;
  }),
  http.patch(`${BASE}/threads/:id`, async ({ params, request }) => {
    const t = mine(params.id);
    if (!t) return undefined;
    const body = (await request.json()) as Partial<Thread>;
    if (body.status && body.status !== t.status) add(t.id, { event_type: "status_change", metadata: { old_status: t.status, new_status: body.status } });
    Object.assign(t, body);
    return HttpResponse.json({ ...t });
  }),
  http.delete(`${BASE}/threads/:id`, ({ params }) => {
    const at = threads.findIndex((t) => t.id === params.id);
    if (at < 0) return undefined;
    threads.splice(at, 1);
    return HttpResponse.json({ deleted: true });
  }),
  http.post(`${BASE}/threads/:id/events`, async ({ params, request }) => {
    if (!mine(params.id)) return undefined;
    const body = (await request.json()) as Partial<ThreadEvent>;
    return HttpResponse.json(add(params.id as string, body), { status: 201 });
  }),
  http.patch(`${BASE}/threads/:id/events/:event`, async ({ params, request }) => {
    const e = events[params.id as string]?.find((x) => x.id === params.event);
    if (!mine(params.id) || !e) return undefined;
    return HttpResponse.json(Object.assign(e, await request.json(), { edited_at: new Date().toISOString() }));
  }),
  http.delete(`${BASE}/threads/:id/events/:event`, ({ params }) => {
    const e = events[params.id as string]?.find((x) => x.id === params.event);
    if (!mine(params.id) || !e) return undefined;
    Object.assign(e, { body: undefined, deleted_at: new Date().toISOString() });
    return HttpResponse.json({ event_id: e.id, deleted: true, thread_deleted: false });
  }),
  http.post(`${BASE}/threads/:id/events/:event/undo`, ({ params }) => {
    const t = mine(params.id);
    const e = events[params.id as string]?.find((x) => x.id === params.event);
    if (!t || !e) return undefined;
    t.status = e.metadata?.["old_status"] as Thread["status"];
    events[t.id] = events[t.id]!.filter((x) => x !== e);
    return HttpResponse.json({ thread_id: t.id, status: t.status });
  }),
  http.post(`${BASE}/threads/:id/insight`, ({ params }) => {
    const t = mine(params.id);
    if (!t) return undefined;
    Object.assign(t, { insight_id: "ins-1", status: "resolved" });
    return HttpResponse.json({ insight_id: "ins-1" });
  }),
  http.post(`${BASE}/threads/:id/validation`, async ({ params, request }) => {
    const t = mine(params.id);
    if (!t) return undefined;
    const { result, reason } = (await request.json()) as { result: string; reason?: string };
    Object.assign(t, { validation_state: result, status: result === "disputed" ? "open" : t.status });
    add(t.id, { event_type: "validation_result", body: reason, metadata: { result } });
    return HttpResponse.json({ ...t });
  }),
  http.post(`${BASE}/threads/:id/validation-request`, ({ params }) => {
    const t = mine(params.id);
    if (!t) return undefined;
    t.validation_state = "pending";
    add(t.id, { event_type: "validation_request" });
    return HttpResponse.json({ ...t });
  }),
];
