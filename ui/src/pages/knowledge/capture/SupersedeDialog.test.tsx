import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";

const mutate = vi.fn();
const state = { isPending: false, isError: false, error: null as unknown };
vi.mock("@/api/admin/hooks", () => ({
  useUpdateInsightStatus: vi.fn(() => ({ mutate, ...state })),
}));
const pages = { data: [] as { page: { id: string; title: string } }[] };
vi.mock("@/api/portal/hooks", () => ({
  useSearchKnowledgePages: vi.fn(() => pages),
}));

import { SupersedeDialog } from "./SupersedeDialog";

function renderDialog(onDone = vi.fn(), onOpenChange = vi.fn()) {
  render(
    <SupersedeDialog insightId="ins-001" open onOpenChange={onOpenChange} onDone={onDone} />,
  );
  return { onDone, onOpenChange };
}

describe("SupersedeDialog (#3022)", () => {
  beforeEach(() => {
    mutate.mockReset();
    state.isPending = false;
    state.isError = false;
    state.error = null;
    pages.data = [];
  });

  it("says what superseding does and offers an optional replacement and a note", () => {
    renderDialog();

    expect(screen.getByRole("dialog", { name: "Mark this insight superseded" })).toBeInTheDocument();
    expect(screen.getByText(/It stops coming up in search/)).toBeInTheDocument();
    expect(screen.getByText("Replaced by (optional)")).toBeInTheDocument();
    expect(screen.getByLabelText("Review note")).toBeInTheDocument();
  });

  it("supersedes with nothing named and the note given", () => {
    const { onDone } = renderDialog();

    fireEvent.change(screen.getByLabelText("Review note"), { target: { value: " moved to hourly " } });
    fireEvent.click(screen.getByRole("button", { name: "Mark superseded" }));

    expect(mutate).toHaveBeenCalledWith(
      { id: "ins-001", status: "superseded", reviewNotes: "moved to hourly", supersededBy: undefined },
      { onSuccess: onDone },
    );
  });

  it("supersedes with a knowledge page found by title", () => {
    pages.data = [{ page: { id: "kp-1", title: "Orders export schedule" } }];
    renderDialog();

    fireEvent.change(screen.getByPlaceholderText("Search knowledge pages..."), {
      target: { value: "orders" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Orders export schedule" }));
    expect(screen.getByText("Knowledge page")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Mark superseded" }));

    expect(mutate.mock.calls[0]?.[0]).toMatchObject({ supersededBy: "mcp:knowledge_page:kp-1" });
  });

  it("clears a picked replacement", () => {
    pages.data = [{ page: { id: "kp-1", title: "Orders export schedule" } }];
    renderDialog();

    fireEvent.change(screen.getByPlaceholderText("Search knowledge pages..."), {
      target: { value: "orders" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Orders export schedule" }));
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(screen.getByPlaceholderText("Search knowledge pages...")).toBeInTheDocument();
  });

  it("says when no page matches", () => {
    renderDialog();
    fireEvent.change(screen.getByPlaceholderText("Search knowledge pages..."), {
      target: { value: "nothing" },
    });
    expect(screen.getByText("No matches.")).toBeInTheDocument();
  });

  it("disables everything while saving", () => {
    state.isPending = true;
    renderDialog();

    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    expect(screen.getByLabelText("Review note")).toBeDisabled();
  });

  it("shows the server's refusal in its own words", () => {
    state.isError = true;
    state.error = new Error("this insight cannot be superseded from its status");
    renderDialog();

    expect(screen.getByRole("alert")).toHaveTextContent(
      "this insight cannot be superseded from its status",
    );
  });

  it("cancels without saving", () => {
    const { onOpenChange } = renderDialog();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(mutate).not.toHaveBeenCalled();
  });
});
