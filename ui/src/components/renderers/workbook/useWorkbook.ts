import { useCallback, useEffect, useRef, useState } from "react";
import { authedFetch } from "@/api/authed";
import { PAGE_ROWS, sheetsURL, type SheetInfo, type SheetPage, type SheetRow, type SheetsError, type SheetsResponse } from "./sheets";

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

const messageOf = (err: unknown): string => (err instanceof Error ? err.message : String(err));

/** The sheet list and the first visible sheet's first page, or why there is none. */
export interface Workbook {
  sheets: SheetInfo[] | null;
  firstPage: SheetPage | null;
  /** The server's own words for a workbook it cannot read. */
  refusal: string | null;
  /** The request did not get an answer, so trying again may help. */
  lost: string | null;
}

const NOTHING: Workbook = { sheets: null, firstPage: null, refusal: null, lost: null };

/**
 * Reads the sheet list, which the route answers with the first visible sheet's
 * first page when no sheet is named.
 */
export function useWorkbook(contentUrl: string, tries: number): Workbook {
  const [book, setBook] = useState<Workbook>(NOTHING);
  useEffect(() => {
    let cancelled = false;
    setBook(NOTHING);
    readSheets(sheetsURL(contentUrl, "", 1, PAGE_ROWS))
      .then((read) => {
        if (cancelled) return;
        if (read.ok) setBook({ ...NOTHING, sheets: read.body.sheets ?? [], firstPage: read.body.page ?? null });
        else setBook({ ...NOTHING, refusal: read.body.error });
      })
      .catch((err: unknown) => {
        if (!cancelled) setBook({ ...NOTHING, lost: messageOf(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [contentUrl, tries]);
  return book;
}

/** The words a failed page read is shown with. */
function pageError(read: Read): string {
  if (read.ok) return "the workbook sent no rows";
  // A 404 is a sheet renamed or removed since the list was read; it names the
  // sheets the workbook holds now.
  if (read.status === 404 && read.body.sheets) return `${read.body.error}. The available sheets are ${read.body.sheets.join(", ")}`;
  return read.body.error;
}

export interface SheetRows {
  /** The rows read so far, from the first. Null until the first ones are there. */
  rows: SheetRow[] | null;
  /** Whether the sheet has rows that are not read yet. */
  unread: boolean;
  reading: boolean;
  error: string | null;
  /** Reads on until this many rows are there, or there are no more. */
  need: (count: number) => void;
}

/**
 * The rows of one sheet, read from the server a part at a time as the table
 * asks for them: the next page, or all of them for a search or a sort.
 */
export function useSheetRows(contentUrl: string, sheet: string, first: SheetPage | null): SheetRows {
  const [rows, setRows] = useState<SheetRow[] | null>(first?.rows ?? null);
  const [next, setNext] = useState(first ? nextOf(first) : 1);
  const [reading, setReading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const work = useRef({ want: 0, busy: false, gone: false });

  useEffect(() => {
    const w = work.current;
    w.gone = false;
    return () => { w.gone = true; };
  }, []);

  const need = useCallback((count: number) => {
    const w = work.current;
    w.want = Math.max(w.want, count);
    if (w.busy || next === 0) return;
    w.busy = true;
    setReading(true);
    (async () => {
      let have = rows ?? [];
      let from = next;
      do {
        const read = await readSheets(sheetsURL(contentUrl, sheet, from, PAGE_ROWS));
        if (w.gone) return;
        if (!read.ok || !read.body.page) throw new Error(pageError(read));
        have = [...have, ...read.body.page.rows];
        from = nextOf(read.body.page);
        setRows(have);
        setNext(from);
      } while (from !== 0 && have.length < w.want);
    })()
      .catch((err: unknown) => { if (!w.gone) setError(messageOf(err)); })
      .finally(() => {
        w.busy = false;
        if (!w.gone) setReading(false);
      });
  }, [contentUrl, sheet, rows, next]);

  const empty = rows === null;
  useEffect(() => {
    if (empty) need(1);
  }, [empty, need]);

  return { rows, unread: next !== 0, reading, error, need };
}

const nextOf = (page: SheetPage): number => (page.has_more ? page.next : 0);
