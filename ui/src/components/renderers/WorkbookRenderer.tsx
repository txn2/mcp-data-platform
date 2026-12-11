import { useEffect, useMemo, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Download } from "lucide-react";
import { authedFetch } from "@/api/authed";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { DataTable } from "./DataTable";
import {
  PAGE_ROWS,
  gridOf,
  refusalSentence,
  sheetsURL,
  tabOrder,
  type SheetInfo,
  type SheetPage,
  type SheetsError,
  type SheetsResponse,
} from "./workbook/sheets";

interface WorkbookRendererProps {
  contentUrl: string;
  fileName?: string;
  sizeBytes?: number;
}

/** What a read of the route came back as. */
type Read = { ok: true; body: SheetsResponse } | { ok: false; status: number; body: SheetsError };

async function readSheets(url: string): Promise<Read> {
  // authedFetch carries an API-key session's credential, which a cookie session
  // and a public share page do not need; the route answers with the access it
  // already grants for the bytes.
  const res = await authedFetch(url);
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    body = { error: `the workbook could not be read (HTTP ${res.status})` };
  }
  if (res.ok) return { ok: true, body: body as SheetsResponse };
  return { ok: false, status: res.status, body: body as SheetsError };
}

/**
 * Excel workbook viewer (#2952): a tab per sheet and the sheet's rows in the
 * shared table, read from the content route's `?sheets=1` answer one page at a
 * time. The browser never parses the workbook: the server reads it, by the
 * route's own access, and sends values as Excel displays them.
 *
 * It is the same viewer on every surface the registry serves (Resources,
 * assets, collections, public shares, site files), and Download is always
 * there.
 */
/** The sheet list and the first visible sheet's first page, or why there is none. */
interface Workbook {
  sheets: SheetInfo[] | null;
  firstPage: SheetPage | null;
  refusal: string | null;
}

/**
 * Reads the sheet list, which the route answers with the first visible sheet's
 * first page when no sheet is named.
 */
function useWorkbook(contentUrl: string): Workbook {
  const [book, setBook] = useState<Workbook>({ sheets: null, firstPage: null, refusal: null });
  useEffect(() => {
    let cancelled = false;
    setBook({ sheets: null, firstPage: null, refusal: null });
    readSheets(sheetsURL(contentUrl, "", 1, PAGE_ROWS))
      .then((read) => {
        if (cancelled) return;
        setBook(
          read.ok
            ? { sheets: read.body.sheets ?? [], firstPage: read.body.page ?? null, refusal: null }
            : { sheets: null, firstPage: null, refusal: read.body.error },
        );
      })
      .catch((err: unknown) => {
        if (!cancelled) setBook({ sheets: null, firstPage: null, refusal: messageOf(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [contentUrl]);
  return book;
}

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function DownloadButton({ contentUrl, fileName }: { contentUrl: string; fileName?: string }) {
  return (
    <Button asChild variant="outline" className="shrink-0">
      <a href={contentUrl} download={fileName}>
        <Download />
        Download
      </a>
    </Button>
  );
}

/** The line above the sheets: one sheet is named with its rows, more are counted. */
function summaryOf(ordered: SheetInfo[], sheet: SheetInfo | undefined, sizeBytes?: number): string {
  if (ordered.length === 1 && sheet) return `${sheet.name} · ${rowsLabel(sheet.rows)}`;
  const facts = ["Workbook", `${ordered.length} sheets`];
  if (sizeBytes) facts.push(formatBytes(sizeBytes));
  return facts.join(" · ");
}

export function WorkbookRenderer({ contentUrl, fileName, sizeBytes }: WorkbookRendererProps) {
  const { sheets, firstPage, refusal } = useWorkbook(contentUrl);
  const [current, setCurrent] = useState<string | null>(null);
  const download = <DownloadButton contentUrl={contentUrl} fileName={fileName} />;

  if (refusal) {
    return (
      <div className="space-y-3 rounded-lg border bg-card p-6 text-sm" data-feedback-anchorable data-testid="workbook-refusal">
        {fileName && <p className="font-medium">{fileName}</p>}
        <p>{refusalSentence(refusal)}</p>
        {download}
      </div>
    );
  }
  if (!sheets) {
    return <div className="py-16 text-center text-sm text-muted-foreground">Reading the workbook...</div>;
  }
  return (
    <WorkbookSheets
      contentUrl={contentUrl}
      sheets={sheets}
      firstPage={firstPage}
      current={current}
      onPick={setCurrent}
      sizeBytes={sizeBytes}
      download={download}
    />
  );
}

interface WorkbookSheetsProps {
  contentUrl: string;
  sheets: SheetInfo[];
  firstPage: SheetPage | null;
  current: string | null;
  onPick: (name: string) => void;
  sizeBytes?: number;
  download: ReactNode;
}

/** A read workbook: its summary, its tabs and the sheet picked. */
function WorkbookSheets({ contentUrl, sheets, firstPage, current, onPick, sizeBytes, download }: WorkbookSheetsProps) {
  const ordered = tabOrder(sheets);
  const want = current ?? firstPage?.sheet;
  const sheet = ordered.find((s) => s.name === want) ?? ordered[0];

  return (
    <div className="space-y-3" data-feedback-anchorable data-testid="workbook">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">{summaryOf(ordered, sheet, sizeBytes)}</p>
        {download}
      </div>
      {ordered.length > 1 && <SheetTabs sheets={ordered} current={sheet?.name} onPick={onPick} />}
      {sheet ? (
        <SheetView
          key={sheet.name}
          contentUrl={contentUrl}
          sheet={sheet}
          first={firstPage?.sheet === sheet.name ? firstPage : null}
        />
      ) : (
        <p className="rounded-lg border bg-card p-6 text-sm text-muted-foreground">This workbook has no sheets.</p>
      )}
    </div>
  );
}

function rowsLabel(n: number): string {
  return `${n.toLocaleString()} ${n === 1 ? "row" : "rows"}`;
}

/** A tab per sheet; on a phone, a picker. */
function SheetTabs({ sheets, current, onPick }: { sheets: SheetInfo[]; current?: string; onPick: (name: string) => void }) {
  return (
    <>
      <label className="flex items-center gap-2 text-sm sm:hidden">
        <span className="text-muted-foreground">Sheet</span>
        <select
          className="min-w-0 flex-1 rounded-md border bg-background px-2 py-1.5"
          value={current}
          onChange={(e) => onPick(e.target.value)}
          aria-label="Sheet"
        >
          {sheets.map((s) => (
            <option key={s.name} value={s.name}>
              {s.name} · {s.hidden ? "Hidden" : rowsLabel(s.rows)}
            </option>
          ))}
        </select>
      </label>
      <div role="tablist" aria-label="Sheets" className="hidden flex-wrap gap-1 border-b sm:flex">
        {sheets.map((s) => (
          <button
            key={s.name}
            type="button"
            role="tab"
            aria-selected={s.name === current}
            onClick={() => onPick(s.name)}
            className={cn(
              "-mb-px flex items-center gap-2 border-b-2 px-3 py-1.5 text-sm",
              s.name === current ? "border-primary font-medium" : "border-transparent text-muted-foreground hover:text-foreground",
            )}
          >
            {s.name}
            <span className="rounded bg-muted px-1.5 text-xs text-muted-foreground">
              {s.hidden ? "Hidden" : s.rows.toLocaleString()}
            </span>
          </button>
        ))}
      </div>
    </>
  );
}

interface SheetViewProps {
  contentUrl: string;
  sheet: SheetInfo;
  /** The page the sheet list came with, when it is this sheet's first. */
  first: SheetPage | null;
}

/** The words a failed page read is shown with. */
function pageError(read: Read): string {
  if (read.ok) return "the workbook sent no rows";
  // A 404 is a sheet renamed or removed since the list was read; it names the
  // sheets the workbook holds now.
  if (read.status === 404 && read.body.sheets) return `${read.body.error}. It holds ${read.body.sheets.join(", ")}`;
  return read.body.error;
}

/** One page of one sheet from row `from`: the page the list came with, or a read. */
function useSheetPage(contentUrl: string, sheet: string, from: number, first: SheetPage | null) {
  const [page, setPage] = useState<SheetPage | null>(from === 1 ? first : null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    if (from === 1 && first) {
      setPage(first);
      return;
    }
    let cancelled = false;
    setPage(null);
    setError(null);
    readSheets(sheetsURL(contentUrl, sheet, from, PAGE_ROWS))
      .then((read) => {
        if (cancelled) return;
        if (read.ok && read.body.page) setPage(read.body.page);
        else setError(pageError(read));
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(messageOf(err));
      });
    return () => {
      cancelled = true;
    };
  }, [contentUrl, sheet, from, first]);
  return { page, error };
}

/**
 * The header row's cells: taken from the page that holds them, kept once seen
 * so a later page is named by them too, and read on their own when the page
 * shown is past them. Null when the sheet has no header row.
 */
function useHeaderCells(contentUrl: string, sheet: SheetInfo, page: SheetPage | null): string[] | null {
  const [kept, setKept] = useState<string[] | null>(null);
  const row = sheet.header_row;
  const inPage = page?.rows.find((r) => r.n === row)?.cells ?? null;
  useEffect(() => {
    if (kept || row <= 0 || !page) return;
    if (inPage) {
      setKept(inPage);
      return;
    }
    if (page.from <= row) return;
    let cancelled = false;
    void readSheets(sheetsURL(contentUrl, sheet.name, row, 1)).then((read) => {
      const cells = read.ok ? read.body.page?.rows.find((r) => r.n === row)?.cells : undefined;
      if (!cancelled && cells) setKept(cells);
    });
    return () => {
      cancelled = true;
    };
  }, [contentUrl, sheet.name, row, page, kept, inPage]);
  return kept ?? inPage;
}

function Note({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <p className="rounded-lg border bg-card p-6 text-sm text-muted-foreground" data-testid={testId}>
      {children}
    </p>
  );
}

/** One sheet: its header choice, a page of its rows, and paging between pages. */
function SheetView({ contentUrl, sheet, first }: SheetViewProps) {
  // The starts of the pages already passed, for Previous.
  const [starts, setStarts] = useState<number[]>([1]);
  const from = starts[starts.length - 1] ?? 1;
  const { page, error } = useSheetPage(contentUrl, sheet.name, from, first);
  const [useHeader, setUseHeader] = useState(sheet.header_row > 0);
  const headerCells = useHeaderCells(contentUrl, sheet, page);

  const grid = useMemo(
    () => (page ? gridOf(sheet, page.rows, useHeader ? headerCells : null) : null),
    [sheet, page, useHeader, headerCells],
  );

  if (sheet.rows === 0) {
    return (
      <Note testId="workbook-empty">
        This sheet has no values. It may hold only formatting, a chart or a picture, which the viewer does not show.
      </Note>
    );
  }
  if (error) return <Note>{refusalSentence(error)}</Note>;
  if (!page || !grid) {
    return <div className="py-16 text-center text-sm text-muted-foreground">Reading the sheet...</div>;
  }

  return (
    <DataTable
      columns={grid.columns}
      rows={grid.rows}
      searchLabel="Search this sheet"
      actions={<HeaderChoice sheet={sheet} on={useHeader} onChange={setUseHeader} />}
      footer={<Pager page={page} starts={starts} total={sheet.rows} onStarts={setStarts} />}
    />
  );
}

/** The guessed header row, which can be switched off. */
function HeaderChoice({ sheet, on, onChange }: { sheet: SheetInfo; on: boolean; onChange: (on: boolean) => void }) {
  if (sheet.header_row <= 0) {
    return <span className="text-xs text-muted-foreground">No header row stands out</span>;
  }
  const h = sheet.header_row;
  const title = h === 1 ? "" : h === 2 ? " · row 1 is a title" : ` · rows 1–${h - 1} are a title`;
  return (
    <label className="flex items-center gap-2 text-xs text-muted-foreground">
      <input type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked)} />
      <span>
        {h === 1 ? "First row is the header" : `Row ${h} is the header${title}`}
      </span>
    </label>
  );
}

/**
 * Previous and next between the pages of a sheet, and which rows are shown;
 * nothing when the sheet fits on one page.
 */
function Pager({
  page,
  starts,
  total,
  onStarts,
}: {
  page: SheetPage;
  starts: number[];
  total: number;
  onStarts: (update: (starts: number[]) => number[]) => void;
}): ReactNode {
  const back = starts.length > 1;
  if (!page.has_more && !back) return null;
  const last = page.rows[page.rows.length - 1]?.n ?? page.from;
  return (
    <div className="flex items-center gap-2 text-sm" data-testid="workbook-pager">
      <span className="text-muted-foreground">
        Rows {page.from.toLocaleString()}–{last.toLocaleString()} of {total.toLocaleString()}
      </span>
      <Button type="button" variant="outline" size="sm" onClick={() => onStarts((s) => s.slice(0, -1))} disabled={!back}>
        <ChevronLeft />
        Previous
      </Button>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => onStarts((s) => [...s, page.next])}
        disabled={!page.has_more}
      >
        Next {PAGE_ROWS.toLocaleString()}
        <ChevronRight />
      </Button>
    </div>
  );
}
