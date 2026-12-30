import type { Behind, LogReport, ReportCell, ReportLine } from "@/api/portal/hooks/logReport";
import { sayEntries } from "@/components/logs/logWords";
import { ShareBar } from "@/components/logs/Figures";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@/components/ui/table";

interface Props {
  report: LogReport;
  open?: Behind;
  onOpen: (behind: Behind) => void;
}

const FIGURE = "text-right";

/** One figure for each row and column, each of which opens the entries it counts (#3714). */
export function ReportTable({ report: r, open, onOpen }: Props) {
  const most = Math.max(...r.lines.map((l) => l.total.value), 0);
  const line = { report: r, open, onOpen };
  return (
    <Card className="gap-0 overflow-clip py-0">
      <Table data-grid>
        <TableHeader>
          <TableRow>
            <TableHead>{r.rows.label}</TableHead>
            <TableHead className="w-1/4 max-md:hidden"><span className="sr-only">Share of the largest total</span></TableHead>
            {r.columns_found.map((c) => <TableHead key={c.key} className={FIGURE}>{c.label}</TableHead>)}
            <TableHead className={FIGURE}>Total</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>{r.lines.map((l) => <Line key={l.key} {...line} of={l} row={l.key} most={most} />)}</TableBody>
        <TableFooter><Line {...line} of={{ ...r.all, label: "All" }} /></TableFooter>
      </Table>
    </Card>
  );
}

function Line({ report, of, row, most = 0, open, onOpen }: Props & { of: Pick<ReportLine, "label" | "cells" | "total">; /** Left out for all rows. */ row?: string; most?: number }) {
  const figure = (cell: ReportCell | undefined, name: string, column?: string) => (
    <Figure cell={cell} name={`${of.label}, ${name}`} on={open !== undefined && open.row === row && open.column === column} onPress={() => onOpen({ row, column })} />
  );
  return (
    <TableRow>
      <TableCell className="min-w-36 font-medium whitespace-normal wrap-anywhere">{of.label}</TableCell>
      <TableCell className="max-md:hidden">{most > 0 && <span aria-hidden><ShareBar percent={(of.total.value / most) * 100} label="" /></span>}</TableCell>
      {report.columns_found.map((c) => <TableCell key={c.key} className={FIGURE}>{figure(of.cells[c.key], c.label, c.key)}</TableCell>)}
      <TableCell className={`${FIGURE} font-semibold`}>{figure(of.total, "total")}</TableCell>
    </TableRow>
  );
}

function Figure({ cell, name, on, onPress }: { cell?: ReportCell; name: string; on: boolean; onPress: () => void }) {
  if (!cell || cell.count === 0) return <span className="text-muted-foreground">–<span className="sr-only"> no entries</span></span>;
  return <Button type="button" variant="link" size="text" aria-expanded={on} aria-label={`${name}: ${cell.text}, ${sayEntries(cell.count)}`} title={sayEntries(cell.count)} className="font-[inherit] tabular-nums max-md:min-h-11 max-md:min-w-11 max-md:justify-end" onClick={onPress}>{cell.text}</Button>;
}
