import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { WorkbookRenderer } from "./WorkbookRenderer";
import { columnLetter, gridOf, refusalSentence, sheetsURL, type SheetInfo } from "./workbook/sheets";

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
    expect(tabs.map((t) => t.textContent)).toEqual(["Pages6", "Redirects2", "LookupsHidden"]);
    expect(tabs[0]).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/Workbook · 3 sheets · 88 KB/)).toBeInTheDocument();

    // Row 3 names the columns; rows 1-3 are not in the body.
    await screen.findByText("Book a visit");
    expect(screen.getByRole("columnheader", { name: /Title/ })).toBeInTheDocument();
    expect(screen.queryByText("Site plan")).not.toBeInTheDocument();
    expect(screen.getByText("Row 3 is the header · rows 1–2 are a title")).toBeInTheDocument();
    // The comment is read in its row.
    expect(screen.getByText(/C5 · lee: Waiting on the booking API's sandbox\./)).toBeInTheDocument();

    // Switched off, the columns are letters and every row is shown.
    fireEvent.click(screen.getByRole("checkbox"));
    expect(await screen.findByText("Site plan")).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: /^B/ })).toBeInTheDocument();

    // A hidden sheet opens like any other.
    fireEvent.click(tabs[2] as HTMLElement);
    await waitFor(() => expect(screen.getByRole("tab", { name: /Lookups/ })).toHaveAttribute("aria-selected", "true"));
    expect(await screen.findByText("No header row stands out")).toBeInTheDocument();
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
    expect(screen.getByText("Sheet1 · 3 rows")).toBeInTheDocument();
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
      "This sheet has no values. It may hold only formatting, a chart or a picture, which the viewer does not show.",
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

    const pager = await screen.findByTestId("workbook-pager");
    expect(pager).toHaveTextContent("Rows 1–500 of 1,200");
    fireEvent.click(within(pager).getByRole("button", { name: /Next 500/ }));
    await waitFor(() => expect(screen.getByTestId("workbook-pager")).toHaveTextContent("Rows 501–1,000 of 1,200"));
    expect(calls[calls.length - 1]?.get("sheet")).toBe("Events");
    expect(calls[calls.length - 1]?.get("row")).toBe("501");
    // A later page is still named by the header row.
    expect(screen.getByRole("columnheader", { name: /When/ })).toBeInTheDocument();

    fireEvent.click(within(screen.getByTestId("workbook-pager")).getByRole("button", { name: /Previous/ }));
    await waitFor(() => expect(screen.getByTestId("workbook-pager")).toHaveTextContent("Rows 1–500 of 1,200"));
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
    expect(await screen.findByText("This workbook has no sheet named so. It holds Pages.")).toBeInTheDocument();
  });

  it("offers a sheet picker for a phone", async () => {
    serve((q) => ({
      body: { sheets: [pages, redirects], page: { sheet: q.get("sheet") ?? "Pages", from: 1, rows: pagesRows, has_more: false, next: 0 } },
    }));
    render(<WorkbookRenderer contentUrl={URL_} />);
    const picker = await screen.findByRole("combobox", { name: "Sheet" });
    fireEvent.change(picker, { target: { value: "Redirects" } });
    await waitFor(() => expect(screen.getByRole("tab", { name: /Redirects/ })).toHaveAttribute("aria-selected", "true"));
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
    expect(grid.columns).toEqual(["#", "Total", "B", "Total (C)"]);
    expect(grid.rows[0]).toEqual({ "#": 2, Total: "1", B: "2", "Total (C)": "3" });
  });

  it("ends a refusal as a sentence", () => {
    expect(refusalSentence("cannot read.")).toBe("Cannot read.");
  });
});
