import type { ApprovalFile, ApprovalRequest, FileApprovalState } from "@/api/portal/hooks/approvals";

// The versions of files that somebody has to approve before an automation reads
// them (#2439). One is of a file that the reader cannot open.

const SCRIPT = "script-007";
const NAME = "sync-templates";
const APPROVERS = ["dana@example.com", "operations"];

const TEMPLATES = { reference: "mcp:resource:res-009", kind: "resource" as const, id: "res-009", name: "query-templates.sql" };
const DASHBOARD = { reference: "mcp:asset:ast-001", kind: "asset" as const, id: "ast-001", name: "Q4 Revenue Dashboard" };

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
  request("apr_file_v6", 6, { needed_by: [{ script_id: SCRIPT, script: NAME, owner: "sam@example.com", runs: 1, waiting: 0 }], others: 2 }, { ...decided, status: "approved" }),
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
