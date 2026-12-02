import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { RenameRequest } from "./ApplicationRequests";

// An agent's rename that waits on a person (#2875) reads in Approvals as the
// name it had when asked and the name asked for, whatever the subject's name
// is by the time it is read.

function request(over: Partial<ApprovalRequest>): ApprovalRequest {
  return {
    id: "apr_1",
    subject_kind: "application",
    purpose: "application_rename",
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

describe("RenameRequest", () => {
  it("names an application's rename from and to", () => {
    render(<RenameRequest request={request({ rendering: "orders-portal-dev", target: "orders-portal", application_name: "orders-portal-dev", reason: "dev and prod share it" })} />);
    expect(screen.getByText(/Rename application orders-portal-dev to orders-portal\./)).toBeInTheDocument();
    expect(screen.getByText("Rename")).toBeInTheDocument();
    expect(screen.getByText("“dev and prod share it”")).toBeInTheDocument();
  });

  it("names an automation's rename as a part of a released application", () => {
    render(<RenameRequest request={request({ subject_kind: "script", purpose: "script_rename", rendering: "sync-invoices-dev", target: "sync-invoices", script_name: "sync-invoices" })} />);
    expect(screen.getByText(/Rename automation sync-invoices-dev to sync-invoices, a part of a released application\./)).toBeInTheDocument();
  });
});
