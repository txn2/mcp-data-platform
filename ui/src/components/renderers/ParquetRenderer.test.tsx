import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";

const reads: Array<{ rowStart?: number; rowEnd?: number }> = [];

vi.mock("hyparquet", () => ({
  cachedAsyncBuffer: (b: unknown) => b,
  asyncBufferFromUrl: vi.fn(async ({ byteLength }: { byteLength?: number }) => ({
    byteLength: byteLength ?? 4096,
    slice: vi.fn(),
  })),
  parquetMetadataAsync: vi.fn(async () => ({
    version: 2,
    num_rows: 3n,
    created_by: "parquet-cpp-arrow version 17.0.0",
    metadata_length: 100,
    schema: [
      { name: "schema", num_children: 2 },
      { name: "id", type: "INT64", repetition_type: "OPTIONAL" },
      { name: "t", type: "INT64", repetition_type: "OPTIONAL", logical_type: { type: "TIME", isAdjustedToUTC: false, unit: "MICROS" } },
    ],
    row_groups: [
      { num_rows: 2n, total_byte_size: 10n, columns: [{ meta_data: { codec: "ZSTD" } }] },
      { num_rows: 1n, total_byte_size: 10n, columns: [{ meta_data: { codec: "ZSTD" } }] },
    ],
  })),
  parquetReadObjects: vi.fn(async (opts: { rowStart?: number; rowEnd?: number }) => {
    reads.push({ rowStart: opts.rowStart, rowEnd: opts.rowEnd });
    return Array.from({ length: opts.rowEnd! - opts.rowStart! }, (_, i) => ({ id: BigInt(opts.rowStart! + i + 1), t: BigInt(opts.rowStart! + i + 5) }));
  }),
}));

vi.mock("./parquet/decompressors", () => ({ decompressors: {} }));

import { ParquetRenderer } from "./ParquetRenderer";

beforeEach(() => {
  reads.length = 0;
});
afterEach(cleanup);

describe("ParquetRenderer", () => {
  it("shows the rows, and behind Columns the file's facts and each column's kind", async () => {
    render(<ParquetRenderer contentUrl="/content/orders.parquet" fileName="orders.parquet" sizeBytes={2048} />);
    await waitFor(() => expect(screen.getAllByRole("button", { name: /^Open row/ })).toHaveLength(3));
    expect(reads).toEqual([{ rowStart: 0, rowEnd: 3 }]);
    expect(screen.getByRole("link", { name: /Download/ })).toHaveAttribute("href", "/content/orders.parquet");

    fireEvent.click(screen.getByRole("radio", { name: "Columns" }));
    const schema = screen.getByTestId("parquet-schema");
    expect(within(schema).getByText("BIGINT")).toBeInTheDocument();
    expect(within(schema).getByText("Whole number")).toBeInTheDocument();
    expect(within(schema).getByText(/Cannot be used in a table/)).toBeInTheDocument();
    const facts = screen.getByTestId("parquet-facts");
    expect(facts).toHaveTextContent("Rows3");
    expect(facts).toHaveTextContent("2 row groups");
    expect(facts).toHaveTextContent("Zstandard");
    expect(facts).toHaveTextContent("parquet-cpp-arrow version 17.0.0");
  });

  it("reads only the rows on screen, and the rest when they are looked in", async () => {
    const hyparquet = await import("hyparquet");
    const small = await vi.mocked(hyparquet.parquetMetadataAsync)({} as never);
    vi.mocked(hyparquet.parquetMetadataAsync).mockResolvedValueOnce({ ...small, num_rows: 25_000n } as never);
    render(<ParquetRenderer contentUrl="/content/orders.parquet" />);
    await screen.findByText("1 to 200");
    expect(reads).toEqual([{ rowStart: 0, rowEnd: 200 }]);

    fireEvent.click(screen.getByRole("button", { name: "Next rows" }));
    await screen.findByText("201 to 400");
    expect(reads[1]).toEqual({ rowStart: 200, rowEnd: 400 });

    fireEvent.change(screen.getByLabelText("Find in all rows"), { target: { value: "25004" } });
    await screen.findByText("1 of 25,000 rows matches");
    expect(reads.slice(2)).toEqual([{ rowStart: 400, rowEnd: 10_400 }, { rowStart: 10_400, rowEnd: 20_400 }, { rowStart: 20_400, rowEnd: 25_000 }]);
    expect(screen.getByRole("button", { name: "Open row 25000" })).toBeInTheDocument();
  });

  it("says why a file cannot be read, and still offers the download", async () => {
    const hyparquet = await import("hyparquet");
    vi.mocked(hyparquet.parquetMetadataAsync).mockRejectedValueOnce(new Error("parquet file invalid"));
    render(<ParquetRenderer contentUrl="/content/bad.parquet" />);
    expect(await screen.findByText("This Parquet file could not be read")).toBeInTheDocument();
    expect(screen.getByText(/parquet file invalid/, { ignore: false })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Download/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.getAllByRole("button", { name: /^Open row/ })).toHaveLength(3));
  });
});
