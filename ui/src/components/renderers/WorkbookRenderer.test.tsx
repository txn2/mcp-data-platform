import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useIsMobile } from "@/hooks/useIsMobile";
import { WorkbookRenderer } from "./WorkbookRenderer";
import { columnLetter, gridOf, refusalSentence, sheetsURL, type SheetInfo } from "./workbook/sheets";

vi.mock("@/hooks/useIsMobile", () => ({ useIsMobile: vi.fn(() => false) }));

const URL_ = "/api/v1/resources/r1/content";

/** Answers each `?sheets=1` read by the sheet and row it names. */
function serve(answer: (q: URLSearchParams) => { status?: number; body: unknown }) {
  const calls: URLSearchParams[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const q = new URL(String(url), "http://x").searchParams;
      calls.push(q);
      const { status = 200, body } = answer(q);
      return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
    }),
  );
  return calls;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const pages: SheetInfo = {
  name: "Pages",
  hidden: false,
  rows: 6,
  columns: 3,
  header_row: 3,
  comments: [{ cell: "C5", row: 5, col: 3, author: "lee", text: "Waiting on the booking API's sandbox." }],
};
const lookups: SheetInfo = { name: "Lookups", hidden: true, rows: 1, columns: 1, header_row: 0, comments: null };
const redirects: SheetInfo = { name: "Redirects", hidden: false, rows: 2, columns: 2, header_row: 1, comments: [] };

const pagesRows = [
  { n: 1, cells: ["Site plan"] },
  { n: 3, cells: ["Path", "Title", "Owner"] },
  { n: 4, cells: ["/", "Home", "dan"] },
  { n: 5, cells: ["/book", "Book a visit", "lee"] },
];

describe("WorkbookRenderer", () => {
  it("shows a tab per sheet, hidden last, and the first sheet under its guessed header", async () => {
    serve((q) => {
      const sheet = q.get("sheet") ?? "Pages";
      const rows =
        sheet === "Pages" ? pagesRows : sheet === "Redirects" ? [{ n: 1, cells: ["From", "To"] }, { n: 2, cells: ["/old", "/new"] }] : [{ n: 1, cells: ["x"] }];
      return {
        body: {
          sheets: [lookups, pages, redirects],
          page: { sheet, from: 1, rows, has_more: false, next: 0 },
        },
      };
    });
    render(<WorkbookRenderer contentUrl={URL_} fileName="sitemap-plan.xlsx" sizeBytes={88 * 1024} />);

    const tabs = await screen.findAllByRole("tab");
    expect(tabs.map((t) => t.textContent)).toEqual(["Pages", "Redirects", "Lookups (hidden)"]);
    expect(tabs[0]).toHaveAttribute("aria-selected", "true");

    // Row 3 names the columns; rows 1-3 are not in the body.
    await screen.findByText("Book a visit");
    expect(screen.getByRole("columnheader", { name: /Title/ })).toBeInTheDocument();
    expect(screen.queryByText("Site plan")).not.toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Row 3 is the header" })).toBeChecked();
    expect(screen.getByText(/The column names are in row 3/)).toBeInTheDocument();
    // The rows keep the numbers they have in the sheet.
    expect(screen.getByRole("button", { name: "Open row 5" })).toBeInTheDocument();
    // The comment is read in its row.
    expect(screen.getByText(/C5 · lee: Waiting on the booking API's sandbox\./)).toBeInTheDocument();

    // Switched off, the columns are letters and every row is shown.
    fireEvent.click(screen.getByRole("checkbox"));
    expect(await screen.findByText("Site plan")).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "Column B" })).toBeInTheDocument();

    // A hidden sheet opens like any other.
    fireEvent.click(tabs[2] as HTMLElement);
    await waitFor(() => expect(screen.getByRole("tab", { name: /Lookups/ })).toHaveAttribute("aria-selected", "true"));
    expect(await screen.findByText("No header row found")).toBeInTheDocument();
    expect(screen.getByText("This sheet is hidden in Excel.")).toBeInTheDocument();
  });

  it("shows a one-sheet workbook without tabs", async () => {
    serve(() => ({
      body: {
        sheets: [{ name: "Sheet1", hidden: false, rows: 3, columns: 2, header_row: 1, comments: [] }],
        page: {
          sheet: "Sheet1",
          from: 1,
          rows: [
            { n: 1, cells: ["Item", "Amount"] },
            { n: 2, cells: ["Hosting", "$1,200.00"] },
            { n: 3, cells: ["Design", "$8,000.00"] },
          ],
          has_more: false,
          next: 0,
        },
      },
    }));
    render(<WorkbookRenderer contentUrl={URL_} fileName="budget.xlsx" />);
    expect(await screen.findByText("$8,000.00")).toBeInTheDocument();
    expect(screen.queryByRole("tab")).not.toBeInTheDocument();
    expect(screen.getByText("2 rows, 2 columns")).toBeInTheDocument();
    expect(screen.getByText("First row is the header")).toBeInTheDocument();
  });

  it("says an empty sheet has no values", async () => {
    serve((q) => ({
      body: {
        sheets: [pages, { name: "Notes", hidden: false, rows: 0, columns: 0, header_row: 0, comments: [] }],
        page: { sheet: q.get("sheet") ?? "Pages", from: 1, rows: q.get("sheet") === "Notes" ? [] : pagesRows, has_more: false, next: 0 },
      },
    }));
    render(<WorkbookRenderer contentUrl={URL_} />);
    fireEvent.click(await screen.findByRole("tab", { name: /Notes/ }));
    expect(await screen.findByTestId("workbook-empty")).toHaveTextContent(
      "This sheet is empty",
    );
  });

  it("pages a large sheet from the server, forward and back", async () => {
    const events: SheetInfo = { name: "Events", hidden: false, rows: 1200, columns: 2, header_row: 1, comments: [] };
    const calls = serve((q) => {
      const from = Number(q.get("row"));
      const n = Number(q.get("rows"));
      const rows = Array.from({ length: Math.min(n, 1200 - from + 1) }, (_, i) => ({
        n: from + i,
        cells: from + i === 1 ? ["When", "Views"] : [`day ${from + i}`, String(from + i)],
      }));
      const more = from + n <= 1200;
      return { body: { sheets: [events], page: { sheet: "Events", from, rows, has_more: more, next: more ? from + n : 0 } } };
    });
    render(<WorkbookRenderer contentUrl={URL_} />);

    await screen.findByText("1 to 200");
    expect(screen.getByText("1,199 rows, 2 columns")).toBeInTheDocument();
    expect(calls).toHaveLength(1);
    for (const page of ["201 to 400", "401 to 600"]) {
      fireEvent.click(screen.getByRole("button", { name: "Next rows" }));
      await screen.findByText(page);
    }
    expect(calls).toHaveLength(2);
    expect(calls[1]?.get("sheet")).toBe("Events");
    expect(calls[1]?.get("row")).toBe("501");
    // A later page is still named by the header row.
    expect(screen.getByRole("columnheader", { name: /When/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Previous rows" }));
    expect(await screen.findByText("201 to 400")).toBeInTheDocument();

    // What is looked for may be in a part that was not read yet.
    fireEvent.change(screen.getByLabelText("Search this sheet"), { target: { value: "day 1200" } });
    expect(await screen.findByRole("button", { name: "Open row 1200" })).toBeInTheDocument();
    expect(calls).toHaveLength(3);
  });

  it.each([
    ["this workbook is protected with a password, so it cannot be shown here", "This workbook is protected with a password, so it cannot be shown here."],
    ["this file is damaged or is not an Excel workbook, so it cannot be shown here", "This file is damaged or is not an Excel workbook, so it cannot be shown here."],
    [
      "past the cells limit: this workbook is larger than the viewer reads, so it cannot be shown here",
      "This workbook is larger than the viewer reads, so it cannot be shown here (past the cells limit).",
    ],
  ])("shows a workbook that cannot be read, with its download: %s", async (error, shown) => {
    serve(() => ({ status: 422, body: { error } }));
    render(<WorkbookRenderer contentUrl={URL_} fileName="payroll.xlsx" />);
    const box = await screen.findByTestId("workbook-refusal");
    expect(box).toHaveTextContent(shown);
    expect(within(box).getByRole("link", { name: /Download/ })).toHaveAttribute("href", URL_);
  });

  it("names the sheets there are when a sheet has gone since the list was read", async () => {
    serve((q) =>
      q.get("sheet") === "Redirects"
        ? { status: 404, body: { error: "this workbook has no sheet named so", sheets: ["Pages"] } }
        : { body: { sheets: [pages, redirects], page: { sheet: "Pages", from: 1, rows: pagesRows, has_more: false, next: 0 } } },
    );
    render(<WorkbookRenderer contentUrl={URL_} />);
    fireEvent.click(await screen.findByRole("tab", { name: /Redirects/ }));
    expect(await screen.findByText("This workbook has no sheet named so. The available sheets are Pages.")).toBeInTheDocument();
  });

  it("offers the sheets as a list on a phone", async () => {
    vi.mocked(useIsMobile).mockReturnValue(true);
    try {
      serve((q) => ({
        body: { sheets: [pages, redirects], page: { sheet: q.get("sheet") ?? "Pages", from: 1, rows: pagesRows, has_more: false, next: 0 } },
      }));
      render(<WorkbookRenderer contentUrl={URL_} />);
      expect(await screen.findByRole("combobox", { name: "Sheet" })).toHaveTextContent("Pages");
      expect(screen.queryByRole("tab")).toBeNull();
    } finally {
      vi.mocked(useIsMobile).mockReturnValue(false);
    }
  });

  it("moves through the sheets with the arrow keys", async () => {
    serve((q) => ({
      body: { sheets: [pages, redirects], page: { sheet: q.get("sheet") ?? "Pages", from: 1, rows: pagesRows, has_more: false, next: 0 } },
    }));
    render(<WorkbookRenderer contentUrl={URL_} />);
    const first = await screen.findByRole("tab", { name: "Pages" });
    fireEvent.keyDown(first, { key: "ArrowRight" });
    await waitFor(() => expect(screen.getByRole("tab", { name: "Redirects", selected: true })).toHaveFocus());
    await screen.findByText("Book a visit");
    expect(screen.getByRole("tab", { name: "Redirects" })).toHaveFocus();
  });
});

describe("workbook sheets helpers", () => {
  it("builds the sheets URL on a route that already has a query", () => {
    expect(sheetsURL("/portal/view/abc/content?token=t", "Q1 sales", 201, 500)).toBe(
      "/portal/view/abc/content?token=t&sheets=1&sheet=Q1+sales&row=201&rows=500",
    );
  });

  it("names columns as Excel does", () => {
    expect([1, 26, 27, 52, 703].map(columnLetter)).toEqual(["A", "Z", "AA", "AZ", "AAA"]);
  });

  it("tells apart a header name that repeats or is empty", () => {
    const sheet: SheetInfo = { name: "s", hidden: false, rows: 2, columns: 3, header_row: 1, comments: [] };
    const grid = gridOf(sheet, [{ n: 2, cells: ["1", "2", "3"] }], ["Total", "", "Total"]);
    expect(grid.columns).toEqual(["Total", "Column B", "Total (C)"]);
    expect(grid.rows[0]).toEqual({ Total: "1", "Column B": "2", "Total (C)": "3" });
    expect(grid.numbers).toEqual([2]);
  });

  it("ends a refusal as a sentence", () => {
    expect(refusalSentence("cannot read.")).toBe("Cannot read.");
  });
});
