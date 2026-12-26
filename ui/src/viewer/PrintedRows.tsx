import { useEffect, useState } from "react";
import { flushSync } from "react-dom";

import { csvLines, csvTable, headerLine } from "@/components/renderers/csvTable";
import { resolveRenderer } from "@/components/renderers/registry";
import { sayCount } from "@/lib/values";
import type { SharedFile } from "./shared";

/** The most rows of a table that go on paper. */
const MOST = 200;

/** Whether PrintedRows stands for the content on paper. */
export function printsRows(file: SharedFile, name: string): boolean {
  return file.content !== undefined && resolveRenderer({ contentType: file.contentType, fileName: name }).kind === "table";
}

/**
 * The rows of a table on paper. On the screen a table draws only the rows in
 * view, which would print as the few that happen to be there.
 */
export function PrintedRows({ file, name }: { file: SharedFile; name: string }) {
  const { delimiter } = resolveRenderer({ contentType: file.contentType, fileName: name });
  const table = printsRows(file, name);
  const [printing, setPrinting] = useState(false);
  useEffect(() => {
    if (!table) return;
    const begin = () => flushSync(() => setPrinting(true));
    const end = () => setPrinting(false);
    window.addEventListener("beforeprint", begin);
    window.addEventListener("afterprint", end);
    return () => {
      window.removeEventListener("beforeprint", begin);
      window.removeEventListener("afterprint", end);
    };
  }, [table]);
  if (!table || !printing) return null;
  const lines = csvLines(file.content!, delimiter ?? ",");
  const { columns, rows } = csvTable(lines, headerLine(lines));
  return (
    <div className="hidden print:block">
      <div role="table" className="table w-full text-xs">
        <div role="row" className="table-row font-semibold">
          {columns.map((c) => <div key={c} role="columnheader" className="table-cell border-b px-1.5 py-1 wrap-anywhere">{c}</div>)}
        </div>
        {rows.slice(0, MOST).map((r, i) => (
          <div key={i} role="row" className="table-row">
            {columns.map((c) => <div key={c} role="cell" className="table-cell border-b px-1.5 py-1 wrap-anywhere">{String(r[c] ?? "")}</div>)}
          </div>
        ))}
      </div>
      {rows.length > MOST && <p className="mt-2">Rows 1 to {MOST} of {sayCount(rows.length)}. Download the file to see all rows.</p>}
    </div>
  );
}
