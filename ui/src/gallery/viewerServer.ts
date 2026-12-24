import { delay, http, HttpResponse } from "msw";
import type { SheetInfo, SheetRow } from "@/components/renderers/workbook/sheets";
import { LOCKED_PDF, PARQUET_FILE, PDF_FILE } from "./viewerFiles";

// The files the gallery's viewers read by address, answered as the server would.

export const FILES = "/gallery-files";

const bytesOf = (base64: string) => Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));

const STORES = ["Store", "District", "Sales", "Returns", "Open", "Note"];

/** The rows of the sales sheet, as Excel shows them. */
const sale = (i: number): string[] => [
  `Store ${101 + i}`,
  ["North", "South", "East", "West"][i % 4]!,
  (41200 + ((i * 977) % 60000)).toLocaleString("en-US"),
  String(912 + ((i * 131) % 900)),
  i % 9 ? "Yes" : "No",
  i % 9 === 4 ? "" : i % 6 ? "On plan" : "Closed Monday",
];

/** The same table as text. */
export const SALES_CSV = [STORES, ...Array.from({ length: 240 }, (_, i) => sale(i).map((v) => v.replace(",", "")))].map((r) => r.join(",")).join("\n");

const sheet = (name: string, rows: number, header_row: number, more: Partial<SheetInfo> = {}): SheetInfo => ({ name, hidden: false, rows, columns: 6, header_row, comments: [], ...more });

const SHEETS: SheetInfo[] = [
  sheet("Summary", 1203, 3, { comments: [{ cell: "C5", row: 5, col: 3, author: "Marcus Webb", text: "Counted twice, please check." }] }),
  sheet("Returns", 12, 1),
  sheet("Notes", 2, 0, { hidden: true, columns: 1 }),
  sheet("Empty sheet", 0, 0),
];

function rowsOf(name: string): SheetRow[] {
  if (name === "Summary") return [{ n: 1, cells: ["Weekly sales by store"] }, { n: 2, cells: ["Week of December 14, 2026"] }, { n: 3, cells: STORES }, ...Array.from({ length: 1200 }, (_, i) => ({ n: i + 4, cells: sale(i) }))];
  if (name === "Returns") return [{ n: 1, cells: STORES }, ...Array.from({ length: 11 }, (_, i) => ({ n: i + 2, cells: sale(i * 3) }))];
  return name === "Notes" ? [{ n: 1, cells: ["Ask Lena about Store 118"] }, { n: 2, cells: ["Stock is counted on Monday"] }] : [];
}

function sheets(url: string) {
  const q = new URL(url).searchParams;
  const name = q.get("sheet") || "Summary";
  const [from, count] = [Number(q.get("row")), Number(q.get("rows"))];
  const all = rowsOf(name);
  const rows = all.filter((r) => r.n >= from).slice(0, count);
  const last = rows[rows.length - 1]?.n ?? 0;
  const has_more = last < (all[all.length - 1]?.n ?? 0);
  return HttpResponse.json({ sheets: SHEETS, page: { sheet: name, from, rows, has_more, next: has_more ? last + 1 : 0 } });
}

/** Whole, or the part that was asked for. */
function file(request: Request, base64: string, type: string) {
  const all = bytesOf(base64);
  const range = /bytes=(\d*)-(\d*)/.exec(request.headers.get("range") ?? "");
  if (!range) return new HttpResponse(all, { headers: { "Content-Type": type, "Content-Length": String(all.length), "Accept-Ranges": "bytes" } });
  const from = range[1] ? Number(range[1]) : all.length - Number(range[2]);
  const to = range[1] && range[2] ? Math.min(Number(range[2]), all.length - 1) : all.length - 1;
  return new HttpResponse(all.slice(from, to + 1), { status: 206, headers: { "Content-Type": type, "Content-Range": `bytes ${from}-${to}/${all.length}` } });
}

export const viewerHandlers = [
  http.get(`${FILES}/sales.xlsx`, ({ request }) => sheets(request.url)),
  http.get(`${FILES}/damaged.xlsx`, () => HttpResponse.json({ error: "this file is damaged or is not an Excel workbook, so it cannot be shown here" }, { status: 422 })),
  http.get(`${FILES}/report.pdf`, ({ request }) => file(request, PDF_FILE, "application/pdf")),
  http.get(`${FILES}/locked.pdf`, ({ request }) => file(request, LOCKED_PDF, "application/pdf")),
  http.get(`${FILES}/damaged.pdf`, () => new HttpResponse("not a PDF", { headers: { "Content-Type": "application/pdf" } })),
  http.get(`${FILES}/sales.parquet`, ({ request }) => file(request, PARQUET_FILE, "application/vnd.apache.parquet")),
  http.get("/api/v1/portal/assets/gallery-sales/content", () => new HttpResponse(SALES_CSV, { headers: { "Content-Type": "text/csv" } })),
  http.get("/api/v1/portal/assets/gallery-lost/content", () => new HttpResponse("", { status: 500 })),
  http.get(`${FILES}/slow/pdf`, async () => { await delay("infinite"); return new HttpResponse(); }),
  http.get(`${FILES}/failed/pdf`, () => new HttpResponse("The page took too long to draw.", { status: 504 })),
];
