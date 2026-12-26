import { http, HttpResponse } from "msw";

import type { Asked, BenefitKind, Mark, PostStatus } from "@/api/admin/hooks/platformFeedback";
import { mockAsked, mockPosts, mockReasons, mockReleases, type MockPost } from "../data/platformFeedback";
import { mockPersonas } from "../data/personas";
import { mockList, mockPlace, type MockList } from "../serverList";
import { bulkAnswer, noDatabase, problem } from "./answers";
import { mockUndo } from "./shared";

// Platform feedback (#3498 to #3501, internal/admin/platformfeedbackapi).

const FEEDBACK = "/api/v1/admin/platform-feedback";

const STATUS: Record<PostStatus, string> = { open: "Open", planned: "Planned", done: "Shipped", declined: "Declined" };
const DELIVERY: Record<string, string> = { failed: "Not delivered", waiting: "Waiting", sent: "Sent", none: "No channel" };
const BENEFIT: Record<BenefitKind | "", string> = { possible: "New capability", fewer_steps: "Fewer steps", fewer_calls: "Fewer calls", fewer_tokens: "Fewer tokens", "": "Not specified" };
const personaName = (name: string) => mockPersonas.find((p) => p.name === name)?.display_name ?? name;

const mostReported = (a: MockPost, b: MockPost) => b.report_count - a.report_count || b.personas - a.personas || b.sessions - a.sessions;
const byText = (of: (p: MockPost) => string) => (a: MockPost, b: MockPost) => of(a).localeCompare(of(b));

const POSTS: MockList<MockPost> = {
  text: (p) => [p.trying_to, p.blocked_by, p.suggestion, p.observed, p.proposal, p.benefit, p.tool, p.status_release, p.status_reason],
  filters: { kind: (p) => [p.kind], st: (p) => [p.status], tool: (p) => [p.tool], persona: (p) => p.persona_names, del: (p) => [p.delivery], bk: (p) => [p.benefit_kind] },
  labels: { st: (v) => STATUS[v as PostStatus], tool: (v) => v || "None", persona: personaName, del: (v) => DELIVERY[v] ?? v, bk: (v) => BENEFIT[v as BenefitKind] },
  sorts: {
    cnt: (a, b) => -mostReported(a, b), last: byText((p) => p.last_reported_at), first: byText((p) => p.created_at), tool: byText((p) => p.tool),
    personas: (a, b) => a.personas - b.personas, st: byText((p) => STATUS[p.status]), bk: byText((p) => BENEFIT[p.benefit_kind ?? ""]),
  },
  order: mostReported,
};

type AskedRow = Omit<Asked, "id">;
const by = (id: "refusal" | "missing" | "gate" | "pattern" | "all" | "reports" | "per_100") => (a: AskedRow, b: AskedRow) => (a[id] ?? -1) - (b[id] ?? -1);
const ASKED: MockList<AskedRow> = {
  text: (r) => [r.title],
  sorts: { name: (a, b) => a.title.localeCompare(b.title), refusal: by("refusal"), missing: by("missing"), gate: by("gate"), pattern: by("pattern"), all: by("all"), reports: by("reports"), per_100: by("per_100") },
  order: (a, b) => b.all - a.all,
};

/** `?feedback=empty` in the page's address is a portal where no agent has reported anything. */
const posts = () => (new URLSearchParams(window.location.search).get("feedback") === "empty" ? [] : mockPosts);

const itemOf = ({ reports: _reports, channels: _channels, people: _people, has_channels: _has, ...item }: MockPost) => item;
const find = (id: unknown) => mockPosts.find((p) => p.id === id);
const missing = () => problem(404, "This post was not found.");

const NONE = { blocked: 0, improvement: 0 };
const inWeek = (at: string) => Date.now() - Date.parse(at) <= 7 * 24 * 60 * 60_000;
const count = (kind: MockPost["kind"], fits: (p: MockPost) => boolean) => posts().filter((p) => p.kind === kind && fits(p)).length;
const each = (n: (kind: MockPost["kind"]) => number) => ({ blocked: n("blocked"), improvement: n("improvement") });

const ALREADY: Record<PostStatus, string> = { open: "The status is already Open.", planned: "The status is already Planned.", done: "The post is already marked as shipped in this release.", declined: "The post is already declined for this reason." };

function refusalOf({ action, args = {} }: Mark) {
  if (action === "done" && !args.release?.trim()) return problem(400, "release: required when a post is marked shipped");
  if (action === "declined" && !args.reason?.trim()) return problem(400, "reason: required when a post is declined");
  return undefined;
}

export const platformFeedbackHandlers = [
  http.get(`${FEEDBACK}/week`, () => {
    if (noDatabase()) return HttpResponse.json({ enabled: true, recorded: false, open: NONE, undelivered: NONE, reports: NONE, asked: 0, not_accepted: 0, reasons: [] });
    const reasons = posts().length > 0 ? mockReasons : [];
    return HttpResponse.json({
      enabled: true,
      recorded: true,
      open: each((kind) => count(kind, (p) => p.status === "open")),
      undelivered: each((kind) => count(kind, (p) => p.delivery === "failed")),
      reports: each((kind) => posts().filter((p) => p.kind === kind).flatMap((p) => p.reports).filter((r) => inWeek(r.reported_at)).length),
      asked: posts().length > 0 ? mockAsked(7).reduce((n, r) => n + r.all, 0) : 0,
      not_accepted: reasons.reduce((n, r) => n + r.count, 0),
      reasons,
    });
  }),

  http.get(`${FEEDBACK}/posts/list`, ({ request }) => {
    // The server's `all` counts the kind that is asked for.
    const kinds = new URL(request.url).searchParams.getAll("f.kind");
    return mockList(request, posts(), POSTS, { all: posts().filter((p) => kinds.length === 0 || kinds.includes(p.kind)).length });
  }),

  http.post(`${FEEDBACK}/posts/bulk`, async ({ request }) => {
    const change = (await request.json()) as Mark;
    const refused = refusalOf(change);
    if (refused) return refused;
    const { action, args = {} } = change;
    const before = new Map<string, MockPost>();
    const answer = await bulkAnswer(change, (id) => {
      const p = find(id);
      if (!p) return "This post was not found.";
      if (p.status === action && (p.status_release ?? "") === (args.release ?? "") && (p.status_reason ?? "") === (args.reason ?? "")) return ALREADY[action];
      before.set(id, { ...p });
      Object.assign(p, { status: action, status_release: args.release, status_reason: args.reason, status_changed_by: "sarah.chen@example.com", status_changed_at: new Date().toISOString() });
      return undefined;
    }).json();
    const back = () => before.forEach((was, id) => Object.assign(find(id)!, was));
    return HttpResponse.json({ ...answer, posts: [...before.keys()].map((id) => itemOf(find(id)!)), undo: before.size > 0 ? mockUndo(back) : undefined });
  }),

  http.get(`${FEEDBACK}/releases`, () => HttpResponse.json(mockReleases())),

  http.get(`${FEEDBACK}/asked/list`, ({ request }) => {
    const url = new URL(request.url);
    const days = Number(url.searchParams.get("days") ?? "7");
    if (![7, 30, 90].includes(days)) return problem(400, "days: one of 7, 30, 90");
    const rows = mockAsked(days);
    const sums = { asked: rows.reduce((n, r) => n + r.all, 0), reports: rows.reduce((n, r) => n + r.reports, 0) };
    return mockList(request, rows, ASKED, { days, sums, before: days === 90 ? undefined : { asked: Math.round(sums.asked * 0.86), reports: Math.max(0, sums.reports - 3) } });
  }),

  http.get(`${FEEDBACK}/:id/page`, ({ params, request }) => {
    const p = find(params.id);
    return p ? HttpResponse.json({ ...itemOf(p), channels: p.channels, people: p.people, has_channels: p.has_channels, place: mockPlace(request, mockPosts, POSTS, p.id) }) : missing();
  }),

  http.get(`${FEEDBACK}/:id/reports`, ({ params, request }) => {
    const p = find(params.id);
    if (!p) return missing();
    const asked = new URL(request.url).searchParams;
    const [page, per] = [Number(asked.get("page") ?? 1), Number(asked.get("per_page") ?? 20)];
    return HttpResponse.json({ items: p.reports.slice((page - 1) * per, page * per).map((r) => ({ ...r, persona_title: personaName(r.persona) || "Unknown" })), total: p.reports.length, page, per_page: per });
  }),

  http.post(`${FEEDBACK}/:id/resend`, async ({ params, request }) => {
    const p = find(params.id);
    if (!p) return missing();
    const { channel } = (await request.json()) as { channel: string };
    const told = p.channels.find((c) => c.channel === channel);
    if (!told?.can_resend) return problem(400, "The settings do not name this channel.");
    Object.assign(told, { status: "waiting", error: undefined, can_resend: undefined });
    p.delivery = "waiting";
    return new HttpResponse(null, { status: 204 });
  }),

  http.put(`${FEEDBACK}/:id/task`, async ({ params, request }) => {
    const p = find(params.id);
    if (!p) return missing();
    p.task = ((await request.json()) as { task: string }).task || undefined;
    return HttpResponse.json(itemOf(p));
  }),
];
