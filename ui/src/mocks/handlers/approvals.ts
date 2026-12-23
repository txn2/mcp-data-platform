import { http, HttpResponse } from "msw";
import type { ApprovalKind, ApprovalRequest, RecentCall } from "@/api/portal/hooks/approvals";
import { fileApprovalStates, mockFileRequests } from "../data/fileVersions";
import { mockPlanCall, mockPlanRequests } from "../data/plans";

// The Approvals queue (#2437, #2494) and a form's preview: module state, so a
// request filed or decided within one mock session is what the page reads.
//   GET  /portal/approvals, POST /portal/approvals
//   GET  /portal/approvals/files?reference=
//   GET  /portal/approvals/:id, POST /portal/approvals/:id/decide
//   GET  /portal/approvals/:id/calls, GET /portal/approvals/:id/plan/:n
//   POST /portal/scripts/:id/form-preview

const BASE = "/api/v1/portal/approvals";

const requests: ApprovalRequest[] = [
  ...mockPlanRequests,
  ...mockFileRequests,
  {
    id: "apr_intake2",
    subject_kind: "script_version",
    purpose: "form_public",
    script_id: "script-intake",
    script_name: "order-intake",
    version: 2,
    source_sha256: "9f2c4d8e1b7a",
    requester_email: "j.martinez@example.com",
    requester_persona: "analyst",
    reason: "The intake form goes on the public site next week.",
    changes: {
      approved_version: 1,
      diff: "--- version 1 (approved)\n+++ version 2\n@@ -3,3 +3,4 @@\n     return {\n         \"fields\": [\n             {\"name\": \"email\", \"type\": \"email\", \"required\": True},\n+            {\"name\": \"company\", \"type\": \"text\"},\n",
      added: 1,
      removed: 0,
    },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-05T09:30:00Z",
  },
  {
    id: "apr_intake1",
    subject_kind: "script_version",
    purpose: "form_public",
    script_id: "script-intake",
    script_name: "order-intake",
    version: 1,
    source_sha256: "4a1b9c3d2e0f",
    requester_email: "j.martinez@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "approved",
    decided_by: "admin@example.com",
    decided_at: "2026-10-28T15:00:00Z",
    decision_comment: "Fields and confirmation read well.",
    self_approved: false,
    created_at: "2026-10-28T14:00:00Z",
  },
  {
    id: "apr_call_subscribers",
    subject_kind: "call",
    purpose: "call_allowance",
    kind: "call",
    script_id: "",
    version: 0,
    source_sha256: "",
    requester_email: "jo@example.com",
    requester_persona: "marketing",
    reason: "Weekly newsletter import for the Nov 14 send.",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-13T15:41:00Z",
    tool: "api_invoke_endpoint",
    connection: "billing-api",
    operation: "addSubscribers",
    rendering:
      "POST /lists/newsletter-weekly/subscribers     5 items\nheaders  X-Api-Key: {{secret:billing-key}}\nbody     { \"subscribers\": [ { \"email\": \"a@example.com\" }, … 4 more ] }",
    handlers: [{ id: "ch_ratelimit", script: "subscriber-rate-limit", summary: "5 subscribers in one call; the limit is 3 per hour, 0 used." }],
    approvers: ["ops-leads"],
    calls_asked: 1,
  },
  {
    id: "apr_call_leads",
    subject_kind: "call",
    purpose: "call_allowance",
    kind: "call",
    script_id: "",
    version: 0,
    source_sha256: "",
    requester_email: "sarah.chen@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "approved",
    decided_by: "ana@example.com",
    decided_at: "2026-11-13T10:00:00Z",
    self_approved: false,
    created_at: "2026-11-13T09:40:00Z",
    tool: "api_invoke_endpoint",
    connection: "crm",
    operation: "createLead",
    rendering: "POST /leads     1 item",
    approvers: [],
    calls_asked: 10,
    calls_approved: 10,
    calls_used: 3,
    until: "2026-11-15T17:00:00Z",
  },
  {
    id: "apr_handler_paying",
    subject_kind: "script_version",
    purpose: "call_handler",
    kind: "handler_version",
    script_id: "script-paying",
    script_name: "paying-customer-check",
    version: 5,
    source_sha256: "7c1d",
    requester_email: "kim@example.com",
    changes: {
      approved_version: 4,
      diff: "@@ changes since version 4 @@\n-  if acct[\"plan\"] == \"free\":\n+  if acct[\"plan\"] in (\"free\", \"trial\"):\n",
      added: 1,
      removed: 1,
    },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-13T14:10:00Z",
  },
  // #2878: opening a site environment to an application's people, and
  // naming an application environment's identity provider.
  {
    id: "apr_site_app",
    subject_kind: "site_environment",
    purpose: "site_application",
    kind: "site",
    script_id: "",
    site_name: "partner-web",
    target: "prod",
    application_id: "app-partner",
    application_name: "partner-portal",
    rendering: "https://auth.example-business.com/realms/staff as client partner-portal",
    version: 0,
    source_sha256: "site_application:https://auth.example-business.com/realms/staff|partner-portal",
    requester_email: "asset.owner@example.com",
    reason: "Partner staff sign in with the business's accounts.",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-30T09:10:00Z",
  },
  // #2956: an agent asking for another folder behind an address of prod.
  {
    id: "apr_site_folder",
    subject_kind: "site_environment",
    purpose: "site_folder",
    kind: "site",
    script_id: "",
    site_name: "city-news",
    target: "prod",
    rendering: "/content/ from global:Newsroom/live to global:Newsroom/launch",
    version: 0,
    source_sha256: "site_folder:91ab",
    requester_email: "asset.owner@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-30T09:20:00Z",
  },
  {
    id: "apr_idp_prod",
    subject_kind: "application_environment",
    purpose: "application_identity",
    kind: "application",
    script_id: "",
    target: "prod",
    application_id: "app-partner",
    application_name: "partner-portal",
    rendering: "https://auth.example-business.com/realms/staff as client partner-portal",
    version: 0,
    source_sha256: "3f9c",
    requester_email: "asset.owner@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-11-30T09:05:00Z",
  },
];

// recentCalls are a held call's requester's calls of its operation.
/** mockApprovalRequests is the queue the Inbox's Waiting on you reads (#2907). */
export const mockApprovalRequests = requests;

const recentCalls: Record<string, RecentCall[]> = {
  apr_call_subscribers: [
    { at: "2026-11-13T15:41:00Z", items: 5, outcome: "held" },
    { at: "2026-11-13T11:02:00Z", items: 1, outcome: "ran" },
    { at: "2026-11-12T16:20:00Z", items: 2, outcome: "ran" },
  ],
};

// kindOf is the type a request is listed under, as the server reads it.
function kindOf(r: ApprovalRequest): ApprovalKind {
  if (r.subject_kind === "call" || r.subject_kind === "plan") return r.subject_kind;
  if (r.subject_kind === "file_version") return "file";
  if (r.purpose === "call_handler") return "handler_version";
  if (r.purpose === "form_public") return "form";
  return "site";
}

function problem(status: number, detail: string) {
  return HttpResponse.json({ status, detail }, { status });
}

export const approvalHandlers = [
  http.get(BASE, ({ request }) => {
    const url = new URL(request.url);
    const status = url.searchParams.get("status");
    const script = url.searchParams.get("script_id");
    const kind = url.searchParams.get("kind");
    const since = url.searchParams.get("decided_since");
    const site = url.searchParams.get("site");
    const page = Number(url.searchParams.get("page") ?? 1);
    const perPage = Number(url.searchParams.get("per_page") ?? 100);
    const out = requests.filter(
      (r) =>
        (!status || r.status === status) &&
        (!script || r.script_id === script) &&
        (!kind || kindOf(r) === kind) &&
        (!site || r.site_name === site) &&
        (!since || (!!r.decided_at && r.decided_at >= since)),
    );
    // decided_since lists the most recently decided first, as the server does (#2725).
    if (since) out.sort((a, b) => (b.decided_at ?? "").localeCompare(a.decided_at ?? ""));
    const shown = out.slice((page - 1) * perPage, page * perPage);
    return HttpResponse.json({ requests: shown, count: shown.length, total: out.length, page, per_page: perPage });
  }),

  http.post(BASE, async ({ request }) => {
    const body = (await request.json()) as { script?: string; version?: number; reason?: string };
    if (!body.script) return problem(422, "name the script: its id, or the name of one of your scripts");
    const r: ApprovalRequest = {
      id: `apr_${requests.length + 1}`,
      subject_kind: "script_version",
      purpose: "form_public",
      script_id: body.script,
      version: body.version || 3,
      source_sha256: "0000",
      requester_email: "sarah.chen@example.com",
      reason: body.reason,
      changes: { approved_version: 0, added: 0, removed: 0 },
      status: "pending",
      self_approved: false,
      created_at: new Date().toISOString(),
    };
    requests.unshift(r);
    return HttpResponse.json(r);
  }),

  // Where each version of a file stands (#2439).
  http.get(`${BASE}/files`, ({ request }) => {
    const reference = new URL(request.url).searchParams.get("reference") ?? "";
    return HttpResponse.json({ versions: fileApprovalStates(requests, reference) });
  }),

  http.get(`${BASE}/:id`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id);
    return r ? HttpResponse.json(r) : problem(404, "no such request");
  }),

  http.post(`${BASE}/:id/decide`, async ({ params, request }) => {
    const r = requests.find((x) => x.id === params.id);
    if (!r) return problem(404, "no such request");
    if (r.status !== "pending") return problem(409, "the request was already decided");
    const body = (await request.json()) as { decision?: string; comment?: string; calls?: number; until?: string };
    if (r.subject_kind === "call" && body.decision === "approve") {
      if ((body.calls ?? 0) > (r.calls_asked ?? 1)) {
        return problem(422, `${r.calls_asked} calls were asked for; an approval grants at most that many`);
      }
      r.calls_approved = body.calls || r.calls_asked;
      r.calls_used = 0;
      r.until = body.until ?? new Date(Date.now() + 24 * 3600 * 1000).toISOString();
      r.arguments = undefined;
    }
    r.status = body.decision === "approve" ? "approved" : body.decision === "withdraw" ? "withdrawn" : "denied";
    r.decided_by = body.decision === "withdraw" ? r.requester_email : "admin@example.com";
    r.decided_at = new Date().toISOString();
    r.decision_comment = body.comment;
    return HttpResponse.json(r);
  }),

  http.get(`${BASE}/:id/plan/:n`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id);
    if (!r) return problem(404, "no such request");
    if (r.status !== "pending" || !r.plan?.kept) return problem(410, "the plan's recorded calls are not kept");
    const call = mockPlanCall(r, Number(params.n));
    return call ? HttpResponse.json(call) : problem(404, "the plan records no such call");
  }),

  http.get(`${BASE}/:id/calls`, ({ params }) => {
    const r = requests.find((x) => x.id === params.id);
    if (!r) return problem(404, "no such request");
    return HttpResponse.json({ data: recentCalls[r.id] ?? [] });
  }),

  http.post("/api/v1/portal/scripts/:id/form-preview", () =>
    HttpResponse.json({
      id: "fp0123",
      url: "/forms/_preview/fp0123",
      expires_at: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
    }),
  ),
];
