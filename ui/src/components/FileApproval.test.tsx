import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import { versionsForAsset } from "@/mocks/data/assetVersions";
import { handlers } from "@/mocks/handlers";
import { renderAt, serve } from "@/test/serve";
import { FileApproval, useVersionApprovals } from "./FileApproval";
import { VersionHistoryPanel } from "./VersionHistoryPanel";

// Where each version of a file stands on its own page (#2439): beside the
// versions an automation asked to have approved, and beside no other.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const STATES: FileApprovalState[] = [
  { version: 5, status: "pending", request_id: "apr_5" },
  { version: 4, status: "approved", decided_by: "dana@example.com", decided_at: "2026-12-18T10:00:00Z" },
  { version: 3, status: "denied", decided_by: "dana@example.com", decided_at: "2026-12-03T10:00:00Z" },
];

const files = http.get("/api/v1/portal/approvals/files", () => HttpResponse.json({ versions: STATES }));

function Panel({ onNavigate }: { onNavigate: (path: string) => void }) {
  return (
    <VersionHistoryPanel
      versions={versionsForAsset("ast-001")}
      currentVersion={5}
      isLoading={false}
      approvals={useVersionApprovals("asset", "ast-001")}
      onNavigate={onNavigate}
    />
  );
}

describe("the versions of a file", () => {
  it("say who approved or declined each, and link the request that waits", async () => {
    serve(files, ...(handlers as HttpHandler[]));
    const go = vi.fn();
    renderAt("/", () => <Panel onNavigate={go} />);
    const waiting = await screen.findByTestId("version-approval-5");
    expect(waiting).toHaveTextContent("Waiting for approval");
    fireEvent.click(within(waiting).getByRole("button", { name: "Open the request" }));
    expect(go).toHaveBeenCalledWith("/approvals/apr_5");
    expect(screen.getByTestId("version-approval-4")).toHaveTextContent(/^Approved.*by dana/i);
    expect(screen.queryByTestId("version-approval-2")).not.toBeInTheDocument();
  });

  it("have no link for a reader who may not open the request", () => {
    serve(...(handlers as HttpHandler[]));
    renderAt("/", () => <FileApproval state={{ version: 7, status: "pending" }} onNavigate={vi.fn()} />);
    expect(screen.getByTestId("version-approval-7")).toHaveTextContent(/^Waiting for approval$/);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
