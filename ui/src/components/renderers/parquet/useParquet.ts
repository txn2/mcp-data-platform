import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { asyncBufferFromUrl, cachedAsyncBuffer, parquetMetadataAsync, parquetReadObjects, type AsyncBuffer, type FileMetaData } from "hyparquet";
import { authedFetch } from "@/api/authed";
import type { MoreRows } from "../DataTable";
import { decompressors } from "./decompressors";
import { parquetColumns } from "./schema";

/** The open file: the byte source every read goes through, and its footer. */
export interface OpenFile {
  file: AsyncBuffer;
  metadata: FileMetaData;
}

const messageOf = (err: unknown): string => (err instanceof Error ? err.message : String(err));

/**
 * Opens a Parquet file by its footer, which is read by range from its end.
 * Nothing is ever fetched whole, so a large file costs what is on screen.
 */
export function useParquetFile(contentUrl: string, sizeBytes: number | undefined, tries: number) {
  const [state, setState] = useState<{ open: OpenFile | null; error: string | null }>({ open: null, error: null });
  useEffect(() => {
    let cancelled = false;
    setState({ open: null, error: null });
    (async () => {
      // authedFetch carries the session's credential, which an API-key session
      // holds only in JavaScript, so a portal page reads by range as a cookie
      // session does; a public share page has none and needs none.
      const source = await asyncBufferFromUrl({
        url: contentUrl,
        byteLength: sizeBytes || undefined,
        fetch: (url, init) => authedFetch(String(url), init),
      });
      // The next rows are often in a part that was read already.
      const file = cachedAsyncBuffer(source);
      const metadata = await parquetMetadataAsync(file);
      if (!cancelled) setState({ open: { file, metadata }, error: null });
    })().catch((err: unknown) => {
      if (!cancelled) setState({ open: null, error: messageOf(err) });
    });
    return () => {
      cancelled = true;
    };
  }, [contentUrl, sizeBytes, tries]);
  return state;
}

/** Rows read in one go, so that a long read can be stopped and shows what it has. */
const AT_ONCE = 10_000;
/** A search or a sort reads no more than this. */
const MOST_ROWS = 100_000;
const MOST_BYTES = 64 * 1024 * 1024;

/** How far a search or a sort reads: all of an ordinary file, the first part of a very large one. */
export function searchedRows(total: number, bytes: number): number {
  const byBytes = bytes > MOST_BYTES ? Math.floor((total * MOST_BYTES) / bytes) : total;
  return Math.max(1, Math.min(total, MOST_ROWS, byBytes));
}

/** A day is written as a day, not as its first moment. */
function withDays(rows: Record<string, unknown>[], days: string[]) {
  for (const row of rows) {
    for (const c of days) {
      const v = row[c];
      if (v instanceof Date) row[c] = v.toISOString().slice(0, 10);
    }
  }
  return rows;
}

/** The rows of an open file, read as the table asks for them. */
export function useParquetRows({ file, metadata }: OpenFile): { rows: Record<string, unknown>[]; more: MoreRows; error: string | null } {
  const total = Number(metadata.num_rows);
  const days = useMemo(() => parquetColumns(metadata).filter((c) => c.kind === "Date").map((c) => c.name), [metadata]);
  const [rows, setRows] = useState<Record<string, unknown>[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [reading, setReading] = useState(false);
  const work = useRef({ want: 0, busy: false, gone: false });

  useEffect(() => {
    const w = work.current;
    w.gone = false;
    return () => { w.gone = true; };
  }, []);

  const need = useCallback((count: number) => {
    const w = work.current;
    w.want = Math.max(w.want, Math.min(count, total));
    if (w.busy) return;
    w.busy = true;
    setReading(true);
    (async () => {
      let have = rows;
      while (have.length < w.want && !w.gone) {
        const from = have.length;
        const read = await parquetReadObjects({ file, metadata, rowStart: from, rowEnd: Math.min(from + AT_ONCE, w.want), compressors: decompressors });
        if (read.length === 0) throw new Error(`The file ends after ${from} rows and says it has ${total}.`);
        have = [...have, ...withDays(read, days)];
        if (!w.gone) setRows(have);
      }
    })()
      .catch((err: unknown) => { if (!w.gone) setError(messageOf(err)); })
      .finally(() => {
        w.busy = false;
        if (!w.gone) setReading(false);
      });
  }, [file, metadata, total, rows, days]);

  return { rows, error, more: { total, need, reading, most: searchedRows(total, file.byteLength) } };
}
