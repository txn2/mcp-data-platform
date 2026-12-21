import type { ApprovalFile, ApprovalRequest, FileApprovalState } from "@/api/portal/hooks/approvals";
import type { DataHandlerDetail } from "@/api/portal/hooks/scriptHandlers";
import type { ScriptRun, ScriptRunDetail } from "@/api/portal/hooks/scripts";

// Data events and the versions a run needs approved before it reads them
// (#2439), all script-007's: the handlers that run it for each new version of a
// resource, an asset and a file since deleted, the runs those versions
// started, and the requests they wait on. One request is for a file the reader
// cannot open.

const SCRIPT = "script-007";
const NAME = "sync-templates";
const APPROVERS = ["dana@example.com", "operations"];

const TEMPLATES = { reference: "mcp:resource:res-009", kind: "resource" as const, id: "res-009", name: "query-templates.sql" };
const DASHBOARD = { reference: "mcp:asset:ast-001", kind: "asset" as const, id: "ast-001", name: "Q4 Revenue Dashboard" };

function handler(id: string, over: Partial<DataHandlerDetail>): DataHandlerDetail {
  return {
    handler: id,
    kind: "data",
    type: "data",
    name: NAME,
    file: TEMPLATES.reference,
    file_kind: TEMPLATES.kind,
    file_name: TEMPLATES.name,
    approvers: APPROVERS,
    enabled: true,
    environment: "",
    created_by: "sarah.chen@example.com",
    created_at: "2026-12-01T09:00:00Z",
    runs_version: 1,
    ...over,
  };
}

export const mockDataHandlers: DataHandlerDetail[] = [
  handler("dh-templates", { last_version: { version: 7, run_id: "sr_22be02", at: "2026-12-20T08:40:00Z" } }),
  handler("dh-dashboard", {
    file: DASHBOARD.reference,
    file_kind: DASHBOARD.kind,
    file_name: DASHBOARD.name,
    approvers: [],
    versions_not_run: { count: 2, version: 5, at: "2026-12-19T10:02:00Z", reason: "the script needs a value for `region`, and a new version gives it none" },
  }),
  handler("dh-deleted", {
    file: "mcp:resource:res-gone",
    file_name: "",
    file_deleted: true,
    cannot_run: "the resource it watched was deleted",
  }),
];

function request(id: string, version: number, file: Partial<ApprovalFile>, over: Partial<ApprovalRequest> = {}): ApprovalRequest {
  return {
    id,
    subject_kind: "file_version",
    purpose: "file_read",
    kind: "file",
    script_id: "",
    script_name: NAME,
    version,
    source_sha256: "41d0e2a77b39",
    requester_email: "sam@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-12-20T08:40:01Z",
    expires_at: "2026-12-27T08:40:01Z",
    approvers: APPROVERS,
    file: {
      ...TEMPLATES,
      version,
      size_bytes: 8_192,
      sha256: "41d0e2a77b39c4f0d1e88a02b7c6f5e4938271605f4e3d2c1b0a99887766ac9c5a",
      saved_by: "lee@example.com",
      saved_at: "2026-12-20T08:39:00Z",
      kept: true,
      needed_by: [{ script_id: SCRIPT, script: NAME, owner: "sam@example.com", runs: 2, waiting: 2 }],
      ...file,
    },
    ...over,
  };
}

const decided = { decided_by: "dana@example.com", decided_at: "2026-12-18T15:10:00Z", created_at: "2026-12-18T14:55:01Z" };

export const mockFileRequests: ApprovalRequest[] = [
  request("apr_file_v7", 7, { compare_with: 6, approved_before: { version: 6, by: "dana@example.com", at: "2026-12-18T15:10:00Z" } }),
  request("apr_file_v6", 6, { needed_by: [{ script_id: SCRIPT, script: NAME, owner: "sam@example.com", runs: 1, waiting: 0 }] }, { ...decided, status: "approved" }),
  request("apr_file_v5", 5, { needed_by: [{ script_id: SCRIPT, script: NAME, owner: "sam@example.com", runs: 1, waiting: 0 }] }, {
    ...decided,
    status: "denied",
    decided_at: "2026-12-03T10:00:00Z",
    decision_comment: "The store join is missing.",
  }),
  request("apr_file_asset", 5, { ...DASHBOARD, sha256: undefined, compare_with: 4 }),
  request("apr_file_closed", 4, {
    kind: "resource",
    id: "res-private",
    reference: "mcp:resource:res-private",
    name: "price-list.xlsx",
    approved_before: { version: 3, by: "dana@example.com", at: "2026-11-30T09:00:00Z" },
  }),
];

/** fileApprovalStates are where a file's versions stand, as its own page reads them. */
export function fileApprovalStates(requests: ApprovalRequest[], reference: string): FileApprovalState[] {
  return requests
    .filter((r) => r.file?.reference === reference && ["pending", "approved", "denied"].includes(r.status))
    .map((r) => ({
      version: r.version,
      status: r.status as FileApprovalState["status"],
      decided_by: r.decided_by,
      decided_at: r.decided_at,
      request_id: r.id,
    }))
    .sort((a, b) => b.version - a.version);
}

function run(id: string, status: string, at: string, version: number, over: Partial<ScriptRun>): ScriptRun {
  return {
    id,
    status,
    trigger: "data",
    version: 1,
    fire_time: at,
    started_at: at,
    finished_at: at,
    duration_ms: 1_000,
    output_count: 0,
    data: { reference: TEMPLATES.reference, name: TEMPLATES.name, version },
    files: [{ reference: TEMPLATES.reference, name: TEMPLATES.name, version, approved: false }],
    ...over,
  };
}

export const mockFileRuns: ScriptRun[] = [
  run("sr_22be02", "waiting", "2026-12-20T08:40:00Z", 7, { request_id: "apr_file_v7" }),
  run("sr_90ff13", "succeeded", "2026-12-18T15:10:00Z", 6, {
    trigger: "approval",
    continues_run_id: "sr_22be01",
    duration_ms: 22_000,
    files: [{ reference: TEMPLATES.reference, name: TEMPLATES.name, version: 6, approved: true }],
  }),
  run("sr_22be01", "approved", "2026-12-18T14:55:00Z", 6, { request_id: "apr_file_v6" }),
  run("sr_22be00", "declined", "2026-12-02T11:00:00Z", 5, { request_id: "apr_file_v5" }),
];

export const mockFileRunDetails: Record<string, ScriptRunDetail> = Object.fromEntries(
  mockFileRuns.map((r) => [
    r.id,
    {
      ...r,
      script_id: SCRIPT,
      scheduled_for: r.fire_time,
      attempt: 1,
      created_at: r.fire_time,
      metrics: { steps: 90, duration_ms: r.duration_ms, queries: 0, exports: 0 },
      outputs: [],
      log: "",
    } as ScriptRunDetail,
  ]),
);
