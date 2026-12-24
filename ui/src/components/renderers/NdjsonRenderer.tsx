import { lazy, Suspense, useMemo, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Loading, Note } from "@/components/ui/say";
import { ViewerEmpty, ViewerFrame, ViewerIn, ViewerSays } from "@/components/ui/viewer";
import { listed } from "@/lib/fileRows";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { DataTable } from "./DataTable";
import { MAX_RECORDS, parseRecords, tableOf, type Record_ } from "./ndjsonTable";

const JsonRenderer = lazy(() => import("./JsonRenderer").then((m) => ({ default: m.JsonRenderer })));

interface NdjsonRendererProps {
  content: string;
  fileName?: string;
}

type View = "table" | "records";

const VIEWS: { value: View; label: string }[] = [{ value: "table", label: "Table" }, { value: "records", label: "Records" }];

/**
 * One record on each line. An export has the same names on every line, so it
 * opens as a table; a log of events does not, so it opens as a list of records.
 */
export function NdjsonRenderer({ content, fileName }: NdjsonRendererProps) {
  const { records, truncated } = useMemo(() => parseRecords(content), [content]);
  const table = useMemo(() => tableOf(records), [records]);
  const [view, setView] = useState<View>(() => (table.tabular ? "table" : "records"));
  // Choosing draws the other view in place of this one, and the choice with it.
  const [chose, setChose] = useState(false);
  const show = (next: View) => {
    setChose(true);
    setView(next);
  };
  const name = fileName || "Records";

  if (records.length === 0) return <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;
  if (records.every((r) => r.error)) {
    return (
      <ViewerFrame name={name}>
        <ViewerSays error title="No records were found" details={records[0]!.error ?? undefined}>Each line of this file should be one record, and none of them is.</ViewerSays>
      </ViewerFrame>
    );
  }

  const asTable = table.columns.length > 0;
  const lead = asTable && <ShowAs key={view} label="Shown as" value={view} onChange={show} options={VIEWS} focus={chose} />;
  const more = truncated && <Note>The first {sayCount(MAX_RECORDS)} records are shown. Download the file to see them all.</Note>;
  if (view === "table" && asTable) {
    return (
      <DataTable
        name={name}
        columns={table.columns}
        rows={table.rows}
        numbers={table.lines}
        one="record"
        lead={lead}
        note={tableNote(more, table.skipped)}
      />
    );
  }
  return (
    <ViewerFrame name={name} tools={lead} note={more} foot={<span>{plural(records.length, "record")}</span>}>
      <RecordList records={records} fileName={fileName} />
    </ViewerFrame>
  );
}

function tableNote(more: ReactNode, skipped: number[]): ReactNode {
  if (skipped.length === 0) return more;
  return <>{more}<Note>{leftOut(skipped)}</Note></>;
}

/** Which lines the table does not have. Many of them are counted, not named. */
function leftOut(lines: number[]): string {
  const one = lines.length === 1;
  const which = lines.length > 5 ? `${sayCount(lines.length)} lines` : `Line${one ? "" : "s"} ${listed(lines.map(sayCount))}`;
  return `${which} of the file ${one ? "is not a record, so it is" : "are not records, so they are"} left out. The numbers below are the line numbers in the file.`;
}

function RecordList({ records, fileName }: { records: Record_[]; fileName?: string }) {
  const [open, setOpen] = useState<number | null>(null);
  return (
    <div className="divide-y">
      {records.map((rec) => (
        <RecordLine key={rec.line} rec={rec} open={open === rec.line} onToggle={() => setOpen((cur) => (cur === rec.line ? null : rec.line))}>
          <JsonRenderer content={rec.raw} fileName={`${fileName || "Record"}, line ${rec.line}`} />
        </RecordLine>
      ))}
    </div>
  );
}

function RecordLine({ rec, open, onToggle, children }: { rec: Record_; open: boolean; onToggle: () => void; children: ReactNode }) {
  const Arrow = open ? ChevronDown : ChevronRight;
  const row = "flex w-full items-center gap-2 px-3 font-mono text-code";
  if (rec.error) {
    return (
      <div className={cn(row, "min-h-control py-1.5")}>
        <TriangleAlert aria-hidden className="size-4 shrink-0 text-warn" />
        <span className="w-12 shrink-0 text-muted-foreground tabular-nums">{rec.line}</span>
        <span className="min-w-0 flex-1 font-sans"><b>This line is not a record.</b> <span className="text-muted-foreground wrap-anywhere">{rec.error}</span></span>
      </div>
    );
  }
  return (
    <div>
      <Button type="button" variant="ghost" aria-expanded={open} className={cn(row, "justify-start rounded-none border-0 font-normal focus-visible:-outline-offset-2")} onClick={onToggle}>
        <Arrow aria-hidden />
        <span className="w-12 shrink-0 text-left text-muted-foreground tabular-nums">{rec.line}</span>
        <span className="min-w-0 flex-1 truncate text-left">{rec.raw.slice(0, 400)}</span>
      </Button>
      {open && (
        <div className="border-t bg-muted/40 p-3">
          <ViewerIn fill={false} download="place">
            <Suspense fallback={<Loading label="Opening the record"><span /></Loading>}>{children}</Suspense>
          </ViewerIn>
        </div>
      )}
    </div>
  );
}
