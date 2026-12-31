import type { Behind, LogReport, ReportCell, ReportLine } from "@/api/portal/hooks/logReport";
import { sayEntries } from "@/components/logs/logWords";
import { ShareBar } from "@/components/logs/Figures";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { plural } from "@/lib/values";
import { WORK_ITEMS } from "./reportAddress";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@/components/ui/table";

interface Props {
  report: LogReport;
  open?: Behind;
  onOpen: (behind: Behind) => void;
}

const FIGURE = "text-right";
/** On a phone the columns move under the total, which stays in view. */
const TOTAL = `${FIGURE} max-md:sticky max-md:right-0 max-md:border-l max-md:bg-card`;
/** Lines of the cells, not of the rows, so that they move with the two columns that stay. */
const LINES = "max-md:border-separate max-md:border-spacing-0 max-md:[&_td]:border-b max-md:[&_th]:border-b max-md:[&_tfoot_td]:border-b-0";

/** One figure for each row and column, each of which opens the entries it counts (#3714). */
export function ReportTable({ report: r, open, onOpen }: Props) {
  const most = Math.max(...r.lines.map((l) => l.total.value), 0);
  const line = { report: r, open, onOpen };
  return (
    <Card className="gap-0 overflow-clip py-0">
      <Table data-grid className={LINES}>
        <TableHeader>
          <TableRow>
            <TableHead>{r.rows.label}</TableHead>
            <TableHead className="w-1/4 max-md:hidden"><span className="sr-only">Share of the largest total</span></TableHead>
            {r.columns_found.map((c) => <TableHead key={c.key} className={FIGURE}>{c.label}</TableHead>)}
            <TableHead className={TOTAL}>Total</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>{r.lines.map((l) => <Line key={l.key} {...line} of={l} row={l.key} most={most} />)}</TableBody>
        <TableFooter><Line {...line} of={{ ...r.all, label: "All" }} /></TableFooter>
      </Table>
    </Card>
  );
}

function Line({ report, of, row, most = 0, open, onOpen }: Props & { of: Pick<ReportLine, "label" | "cells" | "total">; /** Left out for all rows. */ row?: string; most?: number }) {
  const said = (n: number) => (report.log === WORK_ITEMS ? plural(n, "work item") : sayEntries(n));
  const figure = (cell: ReportCell | undefined, name: string, column?: string) => (
    <Figure cell={cell} said={said} name={`${of.label}, ${name}`} on={open !== undefined && open.row === row && open.column === column} onPress={() => onOpen({ row, column })} />
  );
  return (
    <TableRow>
      <TableCell className="min-w-36 font-medium whitespace-normal wrap-anywhere">{of.label}</TableCell>
      <TableCell className="max-md:hidden">{most > 0 && <span aria-hidden><ShareBar percent={(of.total.value / most) * 100} label="" /></span>}</TableCell>
      {report.columns_found.map((c) => <TableCell key={c.key} className={FIGURE}>{figure(of.cells[c.key], c.label, c.key)}</TableCell>)}
      <TableCell className={`${TOTAL} font-semibold ${row === undefined ? "max-md:bg-muted" : ""}`}>{figure(of.total, "total")}</TableCell>
    </TableRow>
  );
}

function Figure({ cell, said, name, on, onPress }: { cell?: ReportCell; said: (n: number) => string; name: string; on: boolean; onPress: () => void }) {
  if (!cell || cell.count === 0) return <span className="text-muted-foreground">–<span className="sr-only"> none</span></span>;
  return <Button type="button" variant="link" size="text" aria-expanded={on} aria-label={`${name}: ${cell.text}, ${said(cell.count)}`} title={said(cell.count)} className="font-[inherit] tabular-nums max-md:min-h-11 max-md:min-w-11 max-md:justify-end" onClick={onPress}>{cell.text}</Button>;
}
