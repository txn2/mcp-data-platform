import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, waitFor, fireEvent, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TablesPanel } from "./TablesPanel";
import { ConversionBadge, ConvertedNote, progressText, registerAgainBody } from "./ConversionState";
import type { TableRegistration } from "@/api/tables/types";

// Board T2 (#3147): a CSV converted to Parquet is converted on the platform,
// apart from the register. The panel shows the conversion running with its
// progress, reads it again until the table is there, and names why one
// failed with the way to register again.

const BASE: TableRegistration = {
  id: "reg_1",
  source_kind: "resource",
  source_id: "res-1",
  connection: "scratch",
  catalog: "scratch",
  schema: "tables",
  table: "analyst_shipments",
  location: "s3://resources/data/_tables/reg_1/",
  columns: [],
  registered_by: "alice@example.com",
  registered_at: "2026-12-17T10:00:00Z",
  query_table: "scratch.tables.analyst_shipments",
  stale: false,
  repair: false,
  follow: true,
  format: "parquet",
  converted: true,
};

const CONVERTING: TableRegistration = {
  ...BASE,
  state: "converting",
  read_bytes: 812 * 1024 * 1024,
  total_bytes: 2.1 * 1024 * 1024 * 1024,
};

const REGISTERED: TableRegistration = {
  ...BASE,
  columns: [{ name: "shipment_id", type: "BIGINT" }],
  rows: 18402113,
};

// serve answers the panel's reads with each registration list in turn, the
// last one repeated, and records what a register sent.
function serve(lists: TableRegistration[][], posted: unknown[] = []) {
  let read = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/table-connections")) {
        return Promise.resolve(
          new Response(JSON.stringify({ connections: [{ name: "scratch", catalog: "scratch", schema: "tables" }] })),
        );
      }
      if ((init?.method ?? "GET") === "POST") {
        posted.push(JSON.parse(String(init?.body)));
        return Promise.resolve(new Response(JSON.stringify(CONVERTING), { status: 202 }));
      }
      const list = lists[Math.min(read, lists.length - 1)];
      read++;
      return Promise.resolve(new Response(JSON.stringify({ table_registrations: list })));
    }),
  );
  return posted;
}

function renderPanel() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <TablesPanel kind="resource" id="res-1" contentType="application/gzip" filename="shipments.csv.gz" canModify />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("a conversion to Parquet", () => {
  it("shows the progress while it runs and the table when it is done", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    serve([[CONVERTING], [REGISTERED]]);
    renderPanel();

    const running = await screen.findByTestId("table-converting");
    expect(within(running).getByText("Converting")).toBeInTheDocument();
    expect(running).toHaveTextContent("Reading the file and writing Parquet… 37% (812 MB of 2.1 GB)");
    expect(within(running).getByRole("progressbar")).toHaveAttribute("aria-valuenow", "37");
    expect(running).toHaveTextContent("You can leave this page: the table appears when the conversion finishes.");
    expect(screen.queryByTestId("table-converted")).not.toBeInTheDocument();

    await vi.advanceTimersByTimeAsync(3500);
    await waitFor(() => expect(screen.queryByTestId("table-converting")).not.toBeInTheDocument());
    expect(screen.getByTestId("table-converted")).toHaveTextContent(
      "Read from a Parquet copy, rebuilt with each new version of the file.",
    );
    expect(screen.getByText(/18,402,113 rows/)).toBeInTheDocument();
  });

  it("says a table converting a new version still reads the one before", async () => {
    serve([[{ ...REGISTERED, state: "converting", read_bytes: 0, total_bytes: 0 }]]);
    renderPanel();
    const running = await screen.findByTestId("table-converting");
    expect(running).toHaveTextContent("The table keeps reading the version before until the conversion finishes.");
    expect(screen.getByTestId("table-converted")).toBeInTheDocument();
  });

  it("names why a conversion failed and registers the file again", async () => {
    const failed = { ...BASE, state: "failed" as const, conversion_error: "Line 4: x is not a BIGINT.", follow: false };
    const posted = serve([[failed]]);
    renderPanel();
    const alert = await screen.findByTestId("table-conversion-failed");
    expect(alert).toHaveTextContent("The conversion to Parquet failed");
    expect(alert).toHaveTextContent("Line 4: x is not a BIGINT.");

    fireEvent.click(within(alert).getByRole("button", { name: "Register again" }));
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toEqual({ connection: "scratch", table_name: "analyst_shipments", follow: false });
  });

  it("opens the form when the columns given cannot be sent again", async () => {
    serve([[{ ...BASE, state: "failed", conversion_error: "stopped.", columns_given: true }]]);
    renderPanel();
    const alert = await screen.findByTestId("table-conversion-failed");
    fireEvent.click(within(alert).getByRole("button", { name: "Register again" }));
    expect(await screen.findByTestId("table-header")).toBeInTheDocument();
  });

  it("says a failed new version leaves the table on the one before", async () => {
    serve([[{ ...REGISTERED, state: "failed", conversion_error: "The file is not gzip." }]]);
    renderPanel();
    const alert = await screen.findByTestId("table-conversion-failed");
    expect(alert).toHaveTextContent("The new version was not converted");
    expect(alert).toHaveTextContent("The table still reads the version before.");
  });
});

describe("registerAgainBody", () => {
  it("sends the registration as it was made", () => {
    expect(
      registerAgainBody({
        ...REGISTERED,
        headerless: true,
        columns_given: true,
        repair: true,
        columns: [{ name: "a", type: "VARCHAR" }],
      }),
    ).toEqual({ connection: "scratch", table_name: "analyst_shipments", repair: true, header: false, columns: ["a"] });
  });

  it("says when nothing has been read yet", () => {
    expect(progressText({ ...CONVERTING, total_bytes: 0 })).toBe("Reading the file and writing Parquet…");
  });
});

describe("the copy a table reads", () => {
  it("names the copy and the reason, with column names and types set apart", () => {
    render(
      <ConvertedNote
        file="downloads.parquet"
        reg={{
          ...BASE,
          columns: [{ name: "count", type: "BIGINT", stored_as: "UINT32" }],
          converted_because:
            "The file stores `count` as an unsigned integer, which the query engine reads back wrongly. The copy holds the same values as `BIGINT`.",
        }}
      />,
    );
    const note = screen.getByRole("note");
    expect(note).toHaveTextContent("Reads a converted copy of downloads.parquet");
    expect(note).toHaveTextContent("The file stores count as an unsigned integer");
    expect(within(note).getByText("count")).toHaveClass("font-mono");
    expect(within(note).getByText("BIGINT")).toHaveClass("font-mono");
  });

  it("calls a CSV's a Parquet copy, and says nothing of a file read directly or not converted yet", () => {
    const because = "The CSV is compressed, or too large to read directly.";
    render(<ConvertedNote file="shipments.csv.gz" reg={{ ...REGISTERED, converted_because: because }} />);
    expect(screen.getByRole("note")).toHaveTextContent("Reads a Parquet copy of shipments.csv.gz");
    cleanup();
    render(<ConvertedNote file="a.csv" reg={{ ...REGISTERED, converted: false }} />);
    render(<ConvertedNote file="a.csv" reg={{ ...CONVERTING, converted_because: because }} />);
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });
});

describe("a conversion in a list row", () => {
  it("says how far it is, or that it failed, and nothing once it is done", () => {
    const { container, rerender } = render(<ConversionBadge reg={CONVERTING} />);
    expect(container).toHaveTextContent("Converting 37%");
    rerender(<ConversionBadge reg={{ ...CONVERTING, total_bytes: 0 }} />);
    expect(container.textContent).toBe("Converting");
    rerender(<ConversionBadge reg={{ ...BASE, state: "failed" }} />);
    expect(container).toHaveTextContent("Conversion failed");
    rerender(<ConversionBadge reg={REGISTERED} />);
    expect(container).toBeEmptyDOMElement();
  });
});
