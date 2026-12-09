import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { ReleaseMoveRequest } from "./ApplicationRequests";

// An agent's move of a release into an environment only people release into
// (#2968) reads in Approvals as the question the person would have been asked.

function request(over: Partial<ApprovalRequest>): ApprovalRequest {
  return {
    id: "apr_2",
    subject_kind: "application_environment",
    purpose: "application_release",
    script_id: "",
    version: 0,
    source_sha256: "s",
    requester_email: "sam@example.com",
    changes: { approved_version: 0, added: 0, removed: 0 },
    status: "pending",
    self_approved: false,
    created_at: "2026-12-01T10:00:00Z",
    ...over,
  } as ApprovalRequest;
}

describe("ReleaseMoveRequest", () => {
  it("says which release moves where, and that approving covers that move", () => {
    render(
      <ReleaseMoveRequest
        request={request({
          application_name: "orders",
          target: "prod",
          reason: "ship the fix",
          rendering: "An agent asks to promote release 4 of application orders from dev to prod, which runs release 3 now. Accept to do it now.",
        })}
      />,
    );
    expect(screen.getByText(/promote release 4 of application orders from dev to prod, which runs release 3 now\. Asked by sam@example.com/)).toBeInTheDocument();
    expect(screen.queryByText(/Accept to do it now/)).not.toBeInTheDocument();
    expect(screen.getByText("Release")).toBeInTheDocument();
    expect(screen.getByText("“ship the fix”")).toBeInTheDocument();
    expect(screen.getByText(/make this one move/)).toBeInTheDocument();
  });
});
