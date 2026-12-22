import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import type { LibraryPin } from "@/api/portal/hooks/libraryPins";
import { renderWithQuery } from "@/test/applicationHarness";
import { ScriptLibraries, libraryRows } from "./ScriptLibraries";

const vendorLibraries = vi.fn();
vi.mock("@/api/portal/hooks/vendorTemplates", () => ({
  useVendorLibraries: (id: string) => ({ data: id ? vendorLibraries() : undefined }),
}));

afterEach(() => {
  cleanup();
  vendorLibraries.mockReset();
});

const dates: LibraryPin = {
  name: "dates",
  version: 3,
  latest: 5,
  behind: true,
  changes: [
    { version: 4, summary: "Adds week_start(tz).", author: "priya.patel@example.com", created_at: "2026-12-01T00:00:00Z" },
    { version: 5, summary: "", author: "priya.patel@example.com", created_at: "2026-12-10T00:00:00Z" },
  ],
};
const money: LibraryPin = { name: "money", version: 2, latest: 2, behind: false, changes: [] };
const stripe: LibraryPin = { name: "stripe/helpers", version: 12, latest: 0, behind: false, changes: [], vendor: true };

describe("ScriptLibraries (#3252)", () => {
  it("shows each library's pinned and latest version, and what the newer versions changed", () => {
    renderWithQuery(<ScriptLibraries scriptId="s1" libraries={[dates, money]} />);

    const row = within(screen.getByTestId("library-dates"));
    const cells = row.getAllByRole("cell").map((c) => c.textContent);
    expect(cells.slice(1, 4)).toEqual(["v3", "v5", "Behind"]);
    expect(row.getByText("Behind")).toBeInTheDocument();
    expect(row.getByText("Adds week_start(tz).")).toBeInTheDocument();
    expect(row.getByText("No change summary.")).toBeInTheDocument();
    fireEvent.click(row.getByRole("button", { name: /2 newer versions/ }));
    expect(row.queryByText("Adds week_start(tz).")).toBeNull();

    expect(within(screen.getByTestId("library-money")).getByText("Up to date")).toBeInTheDocument();
  });

  it("reads a vendor library's newest version from its catalog", () => {
    vendorLibraries.mockReturnValue([{ name: "stripe/helpers", vendor: "stripe", version: 12, latest: 14, trusted: true }]);
    renderWithQuery(<ScriptLibraries scriptId="s1" libraries={[stripe]} />);

    const row = within(screen.getByTestId("library-stripe/helpers"));
    expect(row.getByText("Vendor, from the stripe API catalog")).toBeInTheDocument();
    expect(row.getByText("v14")).toBeInTheDocument();
    expect(row.getByText("Behind")).toBeInTheDocument();
  });

  it("shows versions only for a library the reader cannot open", () => {
    vendorLibraries.mockReturnValue([]);
    renderWithQuery(<ScriptLibraries scriptId="s1" libraries={[stripe]} />);

    const row = within(screen.getByTestId("library-stripe/helpers"));
    expect(row.getByText(/so its change summaries are not shown/)).toBeInTheDocument();
    expect(row.queryByText("Behind")).toBeNull();
  });

  it("is absent for a script that loads no library", () => {
    const { container } = renderWithQuery(<ScriptLibraries scriptId="s1" />);
    expect(container).toBeEmptyDOMElement();
    expect(libraryRows([], [])).toEqual([]);
  });
});
