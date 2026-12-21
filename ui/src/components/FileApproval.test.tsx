import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { getResponse, http, HttpResponse, type HttpHandler } from "msw";
import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import type { Resource } from "@/api/resources/types";
import { mockResources, mockResourceVersions } from "@/mocks/data/resources";
import { approvalHandlers } from "@/mocks/handlers/approvals";
import { VersionsPanel } from "@/pages/resources/parts/VersionsPanel";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { FileApproval, useVersionApprovals } from "./FileApproval";
import { VersionHistoryPanel } from "./VersionHistoryPanel";
import { versionsForAsset } from "@/mocks/data/assetVersions";

// Where each version of a file stands on its own page (#2439): beside the
// versions an automation asked to have approved, and beside no other.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function serve(...first: HttpHandler[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const res = await getResponse(
        [
          ...first,
          http.get("/api/v1/resources/:id/versions", ({ params }) =>
            HttpResponse.json({ versions: mockResourceVersions[String(params.id)], current: 7, max_versions: 10 }),
          ),
          ...approvalHandlers,
        ],
        new Request(new URL(input, window.location.origin), init),
      );
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  signIn("marcus.johnson@example.com", false);
}

const templates = mockResources.resources.find((r) => r.id === "res-009") as Resource;

describe("a resource's versions", () => {
  it("say who approved or declined each, and link the request that waits", async () => {
    serve();
    const onNavigate = vi.fn();
    renderWithQuery(<VersionsPanel resource={templates} canModify={false} onNavigate={onNavigate} />);
    const waiting = await screen.findByTestId("version-approval-7");
    expect(waiting).toHaveTextContent("Waiting for approval");
    fireEvent.click(within(waiting).getByRole("button", { name: "Open the request" }));
    expect(onNavigate).toHaveBeenCalledWith("/approvals/apr_file_v7");
    expect(screen.getByTestId("version-approval-6")).toHaveTextContent("Approveddana@example.com, 12/18/2026");
    expect(screen.getByTestId("version-approval-5")).toHaveTextContent("Declineddana@example.com, 12/3/2026");
    expect(screen.getByTestId("resource-version-4")).toBeInTheDocument();
    expect(screen.queryByTestId("version-approval-4")).not.toBeInTheDocument();
  });

  it("list as they always did when nobody was asked, or the answer is refused", async () => {
    serve(http.get("/api/v1/portal/approvals/files", () => HttpResponse.json({ detail: "not found" }, { status: 404 })));
    renderWithQuery(<VersionsPanel resource={templates} canModify={false} />);
    expect(await screen.findByTestId("resource-version-7")).toBeInTheDocument();
    expect(screen.queryByTestId("version-approval-7")).not.toBeInTheDocument();
  });
});

describe("an asset's versions", () => {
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

  it("say the same", async () => {
    serve();
    renderWithQuery(<Panel onNavigate={vi.fn()} />);
    expect(await screen.findByTestId("version-approval-5")).toHaveTextContent("Waiting for approvalOpen the request");
    expect(screen.queryByTestId("version-approval-4")).not.toBeInTheDocument();
  });
});

describe("one version's state", () => {
  it("has no link for a reader who may not open the request", () => {
    const state: FileApprovalState = { version: 7, status: "pending" };
    renderWithQuery(<FileApproval state={state} onNavigate={vi.fn()} />);
    expect(screen.getByTestId("version-approval-7")).toHaveTextContent(/^Waiting for approval$/);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
