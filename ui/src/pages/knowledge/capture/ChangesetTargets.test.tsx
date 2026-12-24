import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Changeset } from "@/api/admin/types";

const mutateAsync = vi.fn();
const rollback = { mutateAsync, isPending: false, error: null as Error | null };
const useChangeset = vi.fn((_id: string) => ({ data: undefined as Changeset | undefined }));
vi.mock("@/api/portal/hooks", () => ({
  useRollbackChangeset: () => rollback,
  useChangeset: (id: string) => useChangeset(id),
}));

import { ChangesetDrawer } from "./ChangesetDrawer";
import { ChangesetsTable } from "./ChangesetsTable";
import { AppliedTo } from "./ChangesetTargets";

const base: Changeset = {
  id: "cs-one",
  created_at: "2026-12-23T10:00:00Z",
  target_urn: "kp:refunds",
  change_type: "update_page",
  previous_value: { body: "asked for" },
  new_value: { body: "paid" },
  source_insight_ids: ["i1"],
  approved_by: "",
  applied_by: "ana@example.com",
  rolled_back: false,
  targets: [],
};
const target = (target_urn: string, change_type: string, before: string, after: string) => ({
  target_urn,
  change_type,
  previous_value: { body: before },
  new_value: { body: after },
});
const several: Changeset = {
  ...base,
  id: "cs-four",
  target_urn: "multiple targets",
  change_type: "multiple",
  previous_value: {},
  new_value: {},
  targets: [
    target("mcp:dataset:(trino,acme,retail.sales)", "update_description", "", "Net of refunds"),
    target("mcp:glossary_term:net", "update_description", "Old term", "New term"),
    target("kp:refunds", "update_page", "Asked for", "Paid"),
    target("kp:returns", "create_page", "", "Goods sent back"),
  ],
};

describe("a changeset of several targets", () => {
  beforeEach(() => {
    mutateAsync.mockReset().mockResolvedValue({});
    rollback.error = null;
  });

  it("is one row, naming the first target and how many more", () => {
    const onSelect = vi.fn();
    render(<ChangesetsTable changesets={[several, base]} loading={false} userLabels={{}} onSelect={onSelect} />);
    const row = screen.getByText("mcp:dataset:(trino,acme,retail.sales)").closest("tr")!;
    expect(within(row).getByText("and 3 more")).toBeInTheDocument();
    expect(within(row).getByText("Multiple")).toBeInTheDocument();
    expect(screen.getAllByRole("row")).toHaveLength(3);
    expect(screen.getAllByText(/more$/)).toHaveLength(1);
    fireEvent.click(row);
    expect(onSelect).toHaveBeenCalledWith(several);
  });

  it("shows each target's change and rolls all of them back as one", async () => {
    const onClose = vi.fn();
    render(<ChangesetDrawer changeset={several} onClose={onClose} userLabels={{}} />);
    expect(screen.getByText("Targets (4)")).toBeInTheDocument();
    for (const t of several.targets) {
      const place = screen.getByText(t.target_urn).closest("li")!;
      expect(place).toHaveTextContent(String(t.new_value.body));
      expect(place).toHaveTextContent(`"body": "${t.previous_value.body}"`);
    }
    expect(screen.queryByText("multiple targets")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Rollback Changeset" }));
    expect(screen.getByText(/All 4 targets are restored/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Roll back" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(mutateAsync).toHaveBeenCalledExactlyOnceWith("cs-four");
  });

  it("names the target that keeps it from rolling back", () => {
    rollback.error = new Error("nothing was restored.\nkp:refunds: edited after this changeset");
    render(<ChangesetDrawer changeset={several} onClose={vi.fn()} userLabels={{}} />);
    fireEvent.click(screen.getByRole("button", { name: "Rollback Changeset" }));
    expect(screen.getByRole("alert")).toHaveTextContent("kp:refunds: edited after this changeset");
  });
});

describe("AppliedTo", () => {
  it("names every place an insight was written", () => {
    useChangeset.mockReturnValue({ data: several });
    render(<AppliedTo changesetId="cs-four" />);
    expect(useChangeset).toHaveBeenCalledWith("cs-four");
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(several.targets.map((t) => t.target_urn));
  });

  it("names the one place of a changeset of one, and nothing until it is read", () => {
    useChangeset.mockReturnValue({ data: base });
    const { unmount } = render(<AppliedTo changesetId="cs-one" />);
    expect(screen.getByText("kp:refunds")).toBeInTheDocument();
    unmount();
    useChangeset.mockReturnValue({ data: undefined });
    const { container } = render(<AppliedTo changesetId="cs-one" />);
    expect(container).toBeEmptyDOMElement();
  });
});
