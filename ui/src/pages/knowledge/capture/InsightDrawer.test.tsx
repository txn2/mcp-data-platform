import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import type { Insight } from "@/api/admin/types";

vi.mock("@/api/admin/hooks", () => ({
  useUpdateInsightStatus: vi.fn(() => ({ mutate: vi.fn(), isPending: false, error: null })),
  useInsightPages: vi.fn(() => ({ data: { candidate_pages: [], sections: [] }, isError: false })),
}));
vi.mock("@/api/portal/hooks", () => ({
  useSearchKnowledgePages: vi.fn(() => ({ data: [] })),
  useChangeset: vi.fn(() => ({ data: undefined })),
}));

import { useUpdateInsightStatus } from "@/api/admin/hooks";
import { InsightDrawer } from "./InsightDrawer";

const urn = "urn:li:dataset:(urn:li:dataPlatform:trino,iceberg.inventory.levels,PROD)";

function insight(over: Partial<Insight> = {}): Insight {
  return {
    id: "ins-001",
    created_at: "2026-08-01T10:00:00Z",
    session_id: "sess-1",
    captured_by: "rachel.thompson@example.com",
    persona: "inventory-analyst",
    category: "data_quality",
    insight_text: "inventory_levels holds 1140 rows for warehouse WH-07.",
    confidence: "high",
    entity_urns: [urn],
    related_columns: [],
    suggested_actions: [],
    status: "pending",
    ...over,
  };
}

describe("InsightDrawer", () => {
  it("puts the observed warehouse state beside the claim it is deciding", () => {
    render(
      <InsightDrawer
        insight={insight({
          observed_entities: [
            {
              urn,
              query_table: "iceberg.inventory.levels",
              connection: "primary",
              estimated_rows: 1200,
              conflict: {
                claimed_rows: 1140,
                observed_rows: 1200,
                message: "claim states 1140; the table currently estimates 1200",
              },
            },
          ],
        })}
        onClose={vi.fn()}
        userLabels={{}}
      />,
    );

    expect(screen.getByText("Observed Now")).toBeInTheDocument();
    expect(screen.getByText("iceberg.inventory.levels")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Claim states 1,140; the table currently estimates 1,200.",
    );
    // The advisory never takes the decision away from the reviewer.
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Reject" })).toBeEnabled();
  });

  // #3548: a decision the platform refused says so and keeps the note.
  it("says why a decision was not saved and keeps the review note", () => {
    const mutate = vi.fn();
    vi.mocked(useUpdateInsightStatus).mockReturnValue({ mutate, isPending: false, error: null } as never);
    const onClose = vi.fn();
    const drawer = <InsightDrawer insight={insight()} onClose={onClose} userLabels={{}} />;
    const { rerender } = render(drawer);
    fireEvent.change(screen.getByLabelText("Review Notes"), { target: { value: "Checked against WH-07" } });
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    expect(mutate).toHaveBeenCalledWith({ id: "ins-001", status: "approved", reviewNotes: "Checked against WH-07" }, expect.anything());
    vi.mocked(useUpdateInsightStatus).mockReturnValue({ mutate, isPending: false, error: new Error("insight is no longer pending") } as never);
    rerender(<InsightDrawer insight={insight()} onClose={onClose} userLabels={{ x: "y" }} />);
    expect(screen.getByRole("alert")).toHaveTextContent("The decision was not saved");
    expect(screen.getByRole("alert")).toHaveTextContent("insight is no longer pending");
    expect(screen.getByLabelText("Review Notes")).toHaveValue("Checked against WH-07");
    expect(onClose).not.toHaveBeenCalled();
    vi.mocked(useUpdateInsightStatus).mockReturnValue({ mutate: vi.fn(), isPending: false, error: null } as never);
  });

  // #1257: a rollback returns the insight to the queue rather than discarding
  // it, so the reviewer deciding it next sees the application that was reverted.
  it("explains a pending insight that came back from a rollback", () => {
    render(
      <InsightDrawer
        insight={insight({
          applied_by: "admin@example.com",
          applied_at: "2026-08-02T10:00:00Z",
          changeset_ref: "cs-004",
          review_notes: "Returned to review: changeset cs-004 was rolled back.",
        })}
        onClose={vi.fn()}
        userLabels={{}}
      />,
    );

    expect(
      screen.getByText(/returned to the queue when the changeset below was/i),
    ).toBeInTheDocument();
    expect(screen.getByText("cs-004")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Reject" })).toBeEnabled();
  });

  it("leaves a fresh capture without the rollback explanation", () => {
    render(<InsightDrawer insight={insight()} onClose={vi.fn()} userLabels={{}} />);

    expect(
      screen.queryByText(/returned to the queue when the changeset below was/i),
    ).not.toBeInTheDocument();
  });

  it("shows the drawer unchanged when nothing was observed", () => {
    render(<InsightDrawer insight={insight()} onClose={vi.fn()} userLabels={{}} />);

    expect(screen.queryByText("Observed Now")).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByText(urn)).toBeInTheDocument();
  });
});

// #3022: an applied insight can only be superseded, and a superseded one
// shows who retired it, what replaced it and that its changeset stands.
describe("InsightDrawer, applied and superseded insights", () => {
  const applied = {
    status: "applied",
    reviewed_by: "maria@example.com",
    applied_by: "maria@example.com",
    applied_at: "2026-11-28T10:03:00Z",
    changeset_ref: "cs_7f3a21",
  };

  it("offers Mark superseded on an applied insight instead of Approve and Reject", () => {
    render(<InsightDrawer insight={insight(applied)} onClose={vi.fn()} userLabels={{}} />);

    expect(screen.getByRole("button", { name: "Mark superseded…" })).toBeEnabled();
    expect(screen.getByText(/If it is out of date, mark it superseded/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reject" })).not.toBeInTheDocument();
  });

  it("opens the dialog from the applied insight's footer", () => {
    render(<InsightDrawer insight={insight(applied)} onClose={vi.fn()} userLabels={{}} />);

    fireEvent.click(screen.getByRole("button", { name: "Mark superseded…" }));
    expect(
      screen.getByRole("dialog", { name: "Mark this insight superseded" }),
    ).toBeInTheDocument();
  });

  it("shows the supersede, its replacement and the changeset that still stands", () => {
    render(
      <InsightDrawer
        insight={insight({
          ...applied,
          status: "superseded",
          reviewed_at: "2026-12-03T14:20:00Z",
          review_notes: "Export moved to hourly on Dec 3.",
          superseded_by: "mcp:knowledge_page:orders-export",
        })}
        onClose={vi.fn()}
        userLabels={{}}
      />,
    );

    expect(screen.getByText("Superseded By")).toBeInTheDocument();
    expect(screen.getByText("Superseded At")).toBeInTheDocument();
    expect(screen.getByText("Replaced by")).toBeInTheDocument();
    expect(screen.getByText("(knowledge page)")).toBeInTheDocument();
    expect(screen.getByText("Export moved to hourly on Dec 3.")).toBeInTheDocument();
    expect(screen.getByText(/is still\s+applied/)).toBeInTheDocument();
    expect(screen.getByText("Superseded insights don't come up in search.")).toBeInTheDocument();
    expect(screen.queryByText("Reviewed By")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Mark superseded…" })).not.toBeInTheDocument();
  });

  it("names a replacing insight by its ID", () => {
    render(
      <InsightDrawer
        insight={insight({ ...applied, status: "superseded", superseded_by: "mcp:insight:ins-009" })}
        onClose={vi.fn()}
        userLabels={{}}
      />,
    );

    expect(screen.getByText("ins-009")).toBeInTheDocument();
    expect(screen.getByText("(insight)")).toBeInTheDocument();
  });

  it("leaves out Replaced by when nothing was named", () => {
    render(
      <InsightDrawer
        insight={insight({ ...applied, status: "superseded" })}
        onClose={vi.fn()}
        userLabels={{}}
      />,
    );

    expect(screen.getByText("Superseded By")).toBeInTheDocument();
    expect(screen.queryByText("Replaced by")).not.toBeInTheDocument();
  });
});
