import type { ApprovalRequest, PlanCall } from "@/api/portal/hooks/approvals";
import type { ScriptRun, ScriptRunDetail } from "@/api/portal/hooks/scripts";

// Runs whose writes a policy planned (#2438), and the requests they wait on:
// one that sends exactly what it recorded, one that runs again under a limit,
// one whose connection keeps nothing of what callers send, and one of each way
// a request ends. The runs are script-005's.

const SCRIPT = "script-008";
const NAME = "audience-export";

function request(id: string, over: Partial<ApprovalRequest>): ApprovalRequest {
  return {
    id,
    subject_kind: "plan",
    purpose: "plan_send",
    kind: "plan",
    script_id: SCRIPT,
    script_name: NAME,
    version: 5,
    source_sha256: "a81c",
    requester_email: "sam@example.com",
    requester_persona: "marketing",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-12-20T01:00:09Z",
    expires_at: "2026-12-27T01:00:09Z",
    connection: "acme-mailing",
    handlers: [{ id: "ch_audience", script: "audience-limit", summary: "2,500 addresses in one run is over the limit of 1,000" }],
    approvers: ["dana@example.com"],
    run_id: "sr_7d02c1",
    plan: {
      mode: "exact",
      calls: 6,
      items: 2501,
      kept: true,
      groups: [
        { kind: "call", operation: "addMembers", route: "POST /lists/{id}/members", connection: "acme-mailing", calls: 5, items: 2500 },
        { kind: "call", operation: "sendCampaign", route: "POST /campaigns/{id}/send", connection: "acme-mailing", calls: 1, items: 1 },
      ],
    },
    ...over,
  };
}

const five = {
  mode: "exact" as const,
  calls: 5,
  items: 2500,
  kept: true,
  groups: [{ kind: "call" as const, operation: "addMembers", route: "POST /lists/{id}/members", connection: "acme-mailing", calls: 5, items: 2500 }],
};

const decided = { decided_by: "dana@example.com", decided_at: "2026-12-19T09:15:00Z", created_at: "2026-12-19T01:00:09Z" };

export const mockPlanRequests: ApprovalRequest[] = [
  request("apr_plan_exact", {}),
  request("apr_plan_rerun", { run_id: "sr_7d02c2", plan: { ...five, mode: "rerun", max_calls: 5, max_items: 2750 } }),
  request("apr_plan_unkept", {
    script_name: "payroll-sync",
    connection: "acme-payroll",
    run_id: "sr_7d02c3",
    plan: {
      mode: "rerun",
      calls: 3,
      items: 310,
      max_calls: 3,
      max_items: 310,
      kept: false,
      not_kept: "acme-payroll does not keep what callers send",
      groups: [{ kind: "call", operation: "addPayments", connection: "acme-payroll", calls: 3, items: 310 }],
    },
  }),
  request("apr_plan_sent", { ...decided, status: "approved", run_id: "sr_81ff20", plan: { ...five, result: { run_id: "sr_90ab3e", sent: 5, of: 5 } } }),
  request("apr_plan_declined", { ...decided, status: "denied", run_id: "sr_77aa01", decision_comment: "Use the test list first.", plan: five }),
  request("apr_plan_withdrawn", { ...decided, status: "withdrawn", decided_by: "sam@example.com", run_id: "sr_77aa02", plan: five }),
  request("apr_plan_expired", { status: "expired", decided_at: "2026-12-18T01:00:09Z", run_id: "sr_77aa03", plan: five }),
  request("apr_plan_partway", {
    ...decided,
    status: "approved",
    run_id: "sr_5c90aa",
    plan: {
      ...five,
      result: { run_id: "sr_90ab3f", sent: 3, of: 5, error: "call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422" },
    },
  }),
  request("apr_plan_limit", {
    ...decided,
    status: "approved",
    run_id: "sr_44d1b0",
    plan: { ...five, mode: "rerun", max_calls: 5, max_items: 2500, result: { run_id: "sr_90ab40", sent: 5, of: 5, next_request_id: "apr_plan_rerun" } },
  }),
];

/** mockPlanCall is one recorded call of a pending plan, undefined past its last. */
export function mockPlanCall(r: ApprovalRequest, n: number): PlanCall | undefined {
  const p = r.plan;
  if (!p || n < 1 || n > p.calls) return undefined;
  const last = p.calls === 6 && n === 6;
  const members = Array.from({ length: 500 }, (_, i) => ({ email: `m${(n - 1) * 500 + i}@example.com`, status: "subscribed" }));
  return {
    number: n,
    of: p.calls,
    kind: "call",
    operation: last ? "sendCampaign" : "addMembers",
    route: last ? "POST /campaigns/{id}/send" : "POST /lists/{id}/members",
    connection: r.connection,
    items: last ? 1 : 500,
    arguments: JSON.stringify(last ? { path_params: { id: "c7" } } : { path_params: { id: "7" }, body: { members, token: "{{secret:mailing-key}}" } }, null, 2),
    truncated: false,
  };
}

function run(id: string, status: string, at: string, over: Partial<ScriptRun>): ScriptRun {
  return { id, status, trigger: "schedule", version: 5, fire_time: at, started_at: at, finished_at: at, duration_ms: 9_000, output_count: 0, ...over };
}

const planned = { calls: 5, items: 2500, sent: 0, sent_items: 0 };
const sent = { approved: 5, sent: 5, sent_items: 2500 };

export const mockPlannedRuns: ScriptRun[] = [
  run("sr_7d02c1", "waiting", "2026-12-20T01:00:00Z", { request_id: "apr_plan_exact", plan: { ...planned, calls: 6, items: 2501 } }),
  run("sr_90ab3e", "succeeded", "2026-12-19T09:15:00Z", { trigger: "approval", continues_run_id: "sr_81ff20", duration_ms: 14_000, plan: sent }),
  run("sr_81ff20", "approved", "2026-12-19T01:00:00Z", { request_id: "apr_plan_sent", plan: planned }),
  run("sr_77aa01", "declined", "2026-12-18T01:00:00Z", { request_id: "apr_plan_declined", plan: planned }),
  run("sr_77aa03", "expired", "2026-12-11T01:00:00Z", { request_id: "apr_plan_expired", plan: planned }),
  run("sr_90ab3f", "failed", "2026-12-10T09:40:00Z", {
    trigger: "approval",
    continues_run_id: "sr_5c90aa",
    duration_ms: 6_000,
    error: "Call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422. 3 of 5 calls were sent. The rest were not, and nothing is sent again on its own.",
    plan: { ...sent, sent: 3, sent_items: 1500 },
  }),
  run("sr_90ab40", "waiting", "2026-12-09T09:02:00Z", {
    trigger: "approval",
    continues_run_id: "sr_44d1b0",
    request_id: "apr_plan_rerun",
    duration_ms: 12_000,
    plan: { ...sent, calls: 2, items: 1000 },
  }),
  run("sr_33ff10", "succeeded", "2026-12-08T01:00:00Z", { duration_ms: 11_000, plan: { calls: 1, items: 400, sent: 1, sent_items: 400 } }),
];

export const mockPlannedRunDetails: Record<string, ScriptRunDetail> = Object.fromEntries(
  mockPlannedRuns.map((r) => [
    r.id,
    {
      ...r,
      script_id: SCRIPT,
      scheduled_for: r.fire_time,
      attempt: 1,
      created_at: r.fire_time,
      metrics: { steps: 240, duration_ms: r.duration_ms, queries: 1, exports: 0 },
      outputs: [],
      log: "read 2,500 addresses\n",
    } as ScriptRunDetail,
  ]),
);
