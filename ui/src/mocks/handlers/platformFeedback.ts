import { http, HttpResponse } from "msw";
import type {
  PlatformFeedbackDetail,
  PlatformFeedbackItem,
  PlatformFeedbackPrompts,
  PlatformFeedbackSettingsView,
  PlatformFeedbackStatusChange,
} from "@/api/admin/hooks";

// Platform feedback admin routes (#2820, #2885):
//   GET/PUT /settings/platform-feedback
//   GET     /platform-feedback            (list, with ?kind, ?rank, ?status, ?tool, ?q)
//   GET     /platform-feedback/prompts    (prompts and posts per persona, ?days=7|30|90)
//   GET     /platform-feedback/:id        (one, with reports and deliveries)
//   PUT     /platform-feedback/:id/status
//   POST    /platform-feedback/:id/resend
// `?feedback=empty` on the document's URL empties the list, for a screenshot.

const ADMIN_BASE = "/api/v1/admin";
const now = Date.now();
const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString();

let settings: PlatformFeedbackSettingsView = {
  enabled: true,
  recipients: { people: [], personas: [], channels: [] },
  personas: [],
  session_limit: 5,
  persona_daily_limit: 50,
  updated_by: "admin@example.com",
  updated_at: ago(2 * 24 * 60),
};

// A 120-character word, which nothing but breaking it can fit in a column.
const WORD = "warehouse_exports_2026_11_regional_revenue_reconciliation_final_".repeat(2).slice(0, 120);

const posts: PlatformFeedbackDetail[] = [
  {
    id: "pfb_shared", kind: "blocked", personas: 2, sessions: 3, trying_to: "List the assets shared with me",
    blocked_by: "manage_asset has no filter for items others shared. list returns only the caller's own assets.",
    tool: "manage_asset", suggestion: "A shared_with_me filter on list, or a search source for shared items.",
    status: "open", report_count: 7, created_at: ago(3 * 24 * 60), last_reported_at: ago(60),
    reports: [
      { persona: "analyst", calls: ["mcp:call:9f3c21", "mcp:call:9f3c27"], reported_at: ago(60) },
      { persona: "analyst", calls: ["mcp:call:8a0e14"], reported_at: ago(300) },
      { persona: "data-engineer", calls: ["mcp:call:71bd02"], reported_at: ago(3 * 24 * 60) },
    ],
    deliveries: [
      { channel: "ops-webhook", status: "sent", attempts: 1, sent_at: ago(3 * 24 * 60) },
      { channel: "platform-team", status: "failed", attempts: 3, last_error: "404 channel_not_found" },
    ],
  },
  {
    id: "pfb_csv", kind: "blocked", personas: 1, sessions: 1, trying_to: "Register a CSV with a header row in Excel format",
    blocked_by: "manage_table refused the same file twice: unsupported encoding",
    tool: "manage_table", suggestion: "", status: "open", report_count: 3,
    created_at: ago(26 * 60), last_reported_at: ago(240),
    reports: [{ persona: "analyst", calls: null, reported_at: ago(240) }],
    deliveries: [{ channel: "ops-webhook", status: "failed", attempts: 3, last_error: "502 Bad Gateway" }],
  },
  {
    id: "pfb_persona", kind: "blocked", personas: 1, sessions: 1, trying_to: "Assign a persona to a new user", blocked_by: "No tool assigns personas",
    tool: "", suggestion: "", status: "planned", report_count: 2, created_at: ago(2 * 24 * 60), last_reported_at: ago(24 * 60),
    reports: [{ persona: "admin", calls: [], reported_at: ago(24 * 60) }],
    deliveries: [{ channel: "ops-webhook", status: "sent", attempts: 1, sent_at: ago(2 * 24 * 60) }],
  },
  {
    id: "pfb_bytes", kind: "blocked", personas: 1, sessions: 1, trying_to: "Read a 40 MB export's bytes", blocked_by: "fetch caps the size it returns",
    tool: "fetch", suggestion: "", status: "declined", status_reason: "Results past the fetch cap belong in an export.", report_count: 1, created_at: ago(4 * 24 * 60), last_reported_at: ago(4 * 24 * 60),
    reports: [{ persona: "analyst", calls: ["mcp:call:5c11aa"], reported_at: ago(4 * 24 * 60) }],
    deliveries: [],
  },
  {
    id: "pfb_page", kind: "improvement", trying_to: "", blocked_by: "", tool: "trino_query", suggestion: "",
    observed: "Called trino_query 12 times to page through one table",
    proposal: "An offset or cursor parameter on trino_query, returning a cursor with each page.",
    benefit: "One call per page in place of re-reading every earlier row.", benefit_kind: "fewer_calls",
    status: "open", report_count: 9, personas: 4, sessions: 7, created_at: ago(7 * 24 * 60), last_reported_at: ago(30),
    reports: [
      { persona: "analyst", calls: ["mcp:call:01je8q4m2w", "mcp:call:01je8q5a7k"], reported_at: ago(30) },
      { persona: "finance", calls: ["mcp:call:01je8q6c1p"], reported_at: ago(24 * 60) },
      { persona: "engineer", calls: [], reported_at: ago(5 * 24 * 60) },
    ],
    deliveries: [{ channel: "ops-webhook", status: "sent", attempts: 1, sent_at: ago(7 * 24 * 60) }],
  },
  {
    id: "pfb_params", kind: "improvement", trying_to: "", blocked_by: "", tool: "manage_script", suggestion: "",
    observed: "Patched a script six times to change one constant",
    proposal: "Script parameters editable when running, without a new version.",
    benefit: "No save gate for a value change.", benefit_kind: "fewer_steps",
    status: "planned", report_count: 5, personas: 2, sessions: 5, created_at: ago(5 * 24 * 60), last_reported_at: ago(6 * 60),
    reports: [{ persona: "engineer", calls: ["mcp:call:01je9a0b11"], reported_at: ago(6 * 60) }],
    deliveries: [],
  },
  {
    id: "pfb_tags", kind: "improvement", trying_to: "", blocked_by: "", tool: "manage_asset", suggestion: "",
    observed: "Fetched eight assets to add the same tag to each",
    proposal: "A tag action on many assets in one manage_asset call.",
    benefit: "One call for eight.", benefit_kind: "fewer_calls",
    status: "done", status_release: "v1.172.0", report_count: 3, personas: 3, sessions: 3,
    created_at: ago(9 * 24 * 60), last_reported_at: ago(2 * 24 * 60),
    reports: [{ persona: "analyst", calls: [], reported_at: ago(2 * 24 * 60) }],
    deliveries: [],
  },
  {
    id: "pfb_long", kind: "blocked", personas: 2, sessions: 4,
    trying_to: "Compare the totals in a quarterly revenue workbook saved as a managed resource with the same totals in the warehouse, without downloading the workbook, because the person asked which of its 14 sheets disagree and by how much for each region, and expects to see the query behind every figure in the answer.",
    blocked_by: "manage_table registers only the first sheet of a workbook and has no parameter that names another one, so the other 13 sheets cannot be queried; fetch returns the workbook's metadata rather than its cells, and a script can open it but is stopped at the run memory limit on a file of this size and shape.",
    tool: "manage_table", suggestion: `A sheet parameter on manage_table, by name or by number, and a page of cells from ${WORD}.`,
    status: "open", report_count: 5, created_at: ago(2 * 24 * 60), last_reported_at: ago(20),
    reports: [{ persona: "analyst", calls: ["mcp:call:9f3d01", "mcp:call:9f3d02"], reported_at: ago(20) }],
    deliveries: [{ channel: "ops-webhook", status: "sent", attempts: 1, sent_at: ago(2 * 24 * 60) }],
  },
  {
    id: "pfb_word", kind: "blocked", personas: 1, sessions: 1, trying_to: `Read ${WORD} one row group at a time`,
    blocked_by: `s3_object returns all of ${WORD} or nothing past the size limit`,
    tool: "s3_object", suggestion: "", status: "open", report_count: 2, created_at: ago(30 * 60), last_reported_at: ago(90),
    reports: [{ persona: "engineer", calls: [], reported_at: ago(90) }],
    deliveries: [],
  },
  {
    id: "pfb_cursor", kind: "improvement", trying_to: "", blocked_by: "", tool: "trino_describe_table", suggestion: "",
    observed: `Described ${WORD} to find the three columns that hold dates, and read the names, types and comments of ninety columns each time, because the description has no filter and the session had to read all of it again after the table changed, four times in one afternoon while answering one question about dates.`,
    proposal: "A filter on trino_describe_table by column name or type, and a short form that lists only names and types, so a session that needs three columns reads three, and one that has read the table before can ask for only what changed since the description it already holds in the conversation, by version number.",
    benefit: "Ninety columns of comments are not read four times: about eleven thousand tokens in the session this was observed in, and the answer arrives sooner because the model does not pick the date columns out of a list that is mostly measures, keys and audit fields nobody asked about in the first place here.",
    benefit_kind: "fewer_tokens", status: "open", report_count: 4, personas: 2, sessions: 3, created_at: ago(3 * 24 * 60), last_reported_at: ago(50),
    reports: [{ persona: "analyst", calls: [], reported_at: ago(50) }],
    deliveries: [],
  },
  // Enough shipped posts for a second page, the only one naming notify on it.
  ...Array.from({ length: 60 }, (_, i): PlatformFeedbackDetail => ({
    id: `pfb_shipped_${i}`, kind: "blocked", personas: 1, sessions: 1, trying_to: `Schedule report ${i + 1} for a person in another time zone`,
    blocked_by: "A schedule fires in the deployment's time zone.", tool: i === 59 ? "notify" : "manage_script", suggestion: "",
    status: "done", status_release: "v1.170.0", report_count: 1, created_at: ago((20 + i) * 24 * 60), last_reported_at: ago((20 + i) * 24 * 60),
    reports: [{ persona: "analyst", calls: [], reported_at: ago((20 + i) * 24 * 60) }],
    deliveries: [],
  })),
];

const BENEFIT_ORDER = ["possible", "fewer_steps", "fewer_calls", "fewer_tokens"];

// ranked orders improvements as the server's rank=true does.
function ranked(a: PlatformFeedbackDetail, b: PlatformFeedbackDetail): number {
  const benefit = (p: PlatformFeedbackDetail) => {
    const i = BENEFIT_ORDER.indexOf(p.benefit_kind ?? "");
    return i < 0 ? BENEFIT_ORDER.length : i;
  };
  return (
    b.report_count - a.report_count ||
    b.personas - a.personas ||
    b.sessions - a.sessions ||
    benefit(a) - benefit(b) ||
    b.last_reported_at.localeCompare(a.last_reported_at)
  );
}

function prompts(days: number): PlatformFeedbackPrompts {
  const scale = days / 7;
  const row = (persona: string, refusal: number, missing: number, gate: number, pattern: number, posts: number) => {
    const p = { refusal: Math.round(refusal * scale), missing: Math.round(missing * scale), gate: Math.round(gate * scale), pattern: Math.round(pattern * scale) };
    return { persona, prompts: p, shown: p.refusal + p.missing + p.gate + p.pattern, posts: Math.round(posts * scale) };
  };
  return {
    days,
    personas: [row("analyst", 12, 5, 2, 9, 4), row("engineer", 6, 4, 5, 2, 3), row("finance", 5, 2, 0, 3, 1)],
  };
}

function item(p: PlatformFeedbackDetail): PlatformFeedbackItem {
  const { reports: _r, deliveries: _d, ...rest } = p;
  return rest;
}

function failing(p: PlatformFeedbackDetail): boolean {
  return p.deliveries.some((d) => d.status === "failed");
}

function emptied(): boolean {
  return typeof window !== "undefined" && new URLSearchParams(window.location.search).get("feedback") === "empty";
}

const notFound = () => HttpResponse.json({ detail: "no such platform feedback post" }, { status: 404 });

export const platformFeedbackHandlers = [
  http.get(`${ADMIN_BASE}/settings/platform-feedback`, () => HttpResponse.json(settings)),
  http.put(`${ADMIN_BASE}/settings/platform-feedback`, async ({ request }) => {
    const body = (await request.json()) as Partial<PlatformFeedbackSettingsView>;
    settings = { ...settings, ...body, updated_by: "admin@example.com", updated_at: new Date().toISOString() };
    return HttpResponse.json(settings);
  }),
  http.get(`${ADMIN_BASE}/platform-feedback`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const kind = q.get("kind") || "blocked";
    const status = q.get("status") ?? "";
    const tool = q.get("tool") ?? "";
    const text = (q.get("q") ?? "").toLowerCase();
    const shown = emptied()
      ? []
      : posts.filter(
          (p) =>
            p.kind === kind &&
            (!status || p.status === status) &&
            (!tool || p.tool === tool) &&
            (q.get("delivery") !== "failed" || failing(p)) &&
            (!text ||
              `${p.trying_to} ${p.blocked_by} ${p.suggestion} ${p.observed ?? ""} ${p.proposal ?? ""} ${p.benefit ?? ""}`
                .toLowerCase()
                .includes(text)),
        );
    const ofKind = emptied() ? [] : posts.filter((p) => p.kind === kind);
    const having = (s: string) => ofKind.filter((p) => p.status === s).length;
    const offset = Number(q.get("offset") || 0);
    if (q.get("rank") === "true") shown.sort(ranked);
    else shown.sort((a, b) => b.last_reported_at.localeCompare(a.last_reported_at));
    return HttpResponse.json({
      posts: shown.slice(offset, offset + Number(q.get("limit") || 50)).map(item),
      total: shown.length,
      facets: {
        open: having("open"),
        planned: having("planned"),
        done: having("done"),
        declined: having("declined"),
        tools: [...new Set(ofKind.map((p) => p.tool).filter(Boolean))].sort(),
      },
      stats: emptied()
        ? { open: 0, improvements_open: 0, reports_this_week: 0, refused_this_week: 0, delivery_failures: 0, blocked_failed: 0, improvements_failed: 0, prompts_this_week: 0 }
        : {
            open: posts.filter((p) => p.kind === "blocked" && p.status === "open").length,
            improvements_open: posts.filter((p) => p.kind === "improvement" && p.status === "open").length,
            reports_this_week: 19,
            refused_this_week: 2,
            delivery_failures: posts.flatMap((p) => p.deliveries).filter((d) => d.status === "failed").length,
            blocked_failed: posts.filter((p) => p.kind === "blocked" && failing(p)).length,
            improvements_failed: posts.filter((p) => p.kind === "improvement" && failing(p)).length,
            prompts_this_week: 55,
          },
    });
  }),
  http.get(`${ADMIN_BASE}/platform-feedback/prompts`, ({ request }) => {
    const days = Number(new URL(request.url).searchParams.get("days") || "7");
    if (![7, 30, 90].includes(days)) return HttpResponse.json({ detail: "days: one of 7, 30, 90" }, { status: 400 });
    return HttpResponse.json(emptied() ? { days, personas: [] } : prompts(days));
  }),
  http.get(`${ADMIN_BASE}/platform-feedback/:id`, ({ params }) => {
    const p = posts.find((x) => x.id === params.id);
    return p ? HttpResponse.json(p) : notFound();
  }),
  http.put(`${ADMIN_BASE}/platform-feedback/:id/status`, async ({ params, request }) => {
    const p = posts.find((x) => x.id === params.id);
    if (!p) return notFound();
    const ch = (await request.json()) as PlatformFeedbackStatusChange;
    const release = (ch.release ?? "").trim();
    const reason = (ch.reason ?? "").trim();
    if (ch.status === "done" && !release) return HttpResponse.json({ detail: "release: required when a post is marked shipped" }, { status: 400 });
    if (ch.status === "declined" && !reason) return HttpResponse.json({ detail: "reason: required when a post is declined" }, { status: 400 });
    p.status = ch.status;
    p.status_release = ch.status === "done" ? release : undefined;
    p.status_reason = ch.status === "declined" ? reason : undefined;
    p.status_changed_by = "admin@example.com";
    p.status_changed_at = new Date().toISOString();
    return HttpResponse.json(p);
  }),
  http.post(`${ADMIN_BASE}/platform-feedback/:id/resend`, async ({ params, request }) => {
    const p = posts.find((x) => x.id === params.id);
    if (!p) return notFound();
    const { channel } = (await request.json()) as { channel: string };
    const d = p.deliveries.find((x) => x.channel === channel);
    if (d) Object.assign(d, { status: "pending", last_error: undefined });
    return new HttpResponse(null, { status: 204 });
  }),
];
