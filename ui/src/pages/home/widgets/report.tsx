import { useLogReport, type LogReport } from "@/api/portal/hooks/logReport";
import { useSavedReports, type SavedReport } from "@/api/portal/hooks/savedReports";
import { ShareBar } from "@/components/logs/Figures";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { plural } from "@/lib/values";
import { askedOf, toReport } from "@/pages/projects/reports/reportAddress";
import { Nothing, PartLink } from "../Part";
import type { Settings, Widget } from "./contract";

/** `saved` is left out before one is chosen, and where it is gone, and `report` where what it is of is. */
interface Shown {
  saved?: SavedReport;
  report?: LogReport;
}

/** A report of a logbook, a field or a project that is gone is not one that could not be loaded. */
const REFUSED = [400, 403, 404];

const wasRefused = (error: unknown) => REFUSED.includes((error as { status?: number } | null)?.status ?? 0);

/** What a saved report is of. What was read before says nothing of what the reader has access to now, so a refusal leaves nothing. */
function useFigures(saved?: SavedReport) {
  const read = useLogReport(saved ? askedOf(saved.look, saved.look.log ?? "") : { log: "" });
  const gone = wasRefused(read.error);
  return { report: saved && !gone ? read.data : undefined, gone, isError: read.isError && !gone, refetch: read.refetch };
}

function useRead({ report: id }: Settings, on: boolean) {
  const all = useSavedReports(on);
  const saved = all.data?.find((r) => r.id === id);
  const { report, gone, isError, refetch } = useFigures(saved);
  const settled = all.data !== undefined && (!saved || gone || report !== undefined);
  return { data: settled ? { saved, report } : undefined, isError: all.isError || isError, refetch: saved ? refetch : all.refetch } as ReturnType<Widget<Shown>["useRead"]>;
}

const Bars = ({ report, n }: { report: LogReport; n: number }) => {
  const most = Math.max(...report.lines.map((l) => l.total.value), 0);
  return (
    <ul className="grid gap-2 py-1">
      {report.lines.slice(0, n).map((l) => (
        <li key={l.key} className="grid gap-1">
          <span className="flex justify-between gap-3"><span className="min-w-0 wrap-anywhere">{l.label}</span><span className="font-semibold tabular-nums">{l.total.text}</span></span>
          <ShareBar percent={most > 0 ? (l.total.value / most) * 100 : 0} label="" />
        </li>
      ))}
    </ul>
  );
};

const FIGURE = "text-right tabular-nums max-md:px-1.5";
const TOTAL = `${FIGURE} pr-0 max-md:sticky max-md:right-0 max-md:bg-card`;

const Figures = ({ report, n }: { report: LogReport; n: number }) => (
  <Table data-grid>
    <TableHeader><TableRow><TableHead className="pl-0">{report.rows.label}</TableHead>{report.columns_found.map((c) => <TableHead key={c.key} className={FIGURE}>{c.label}</TableHead>)}<TableHead className={TOTAL}>Total</TableHead></TableRow></TableHeader>
    <TableBody>
      {report.lines.slice(0, n).map((l) => (
        <TableRow key={l.key}><TableCell className="pl-0 whitespace-normal wrap-anywhere">{l.label}</TableCell>{report.columns_found.map((c) => <TableCell key={c.key} className={FIGURE}>{l.cells[c.key]?.text ?? "–"}</TableCell>)}<TableCell className={`${TOTAL} font-semibold`}>{l.total.text}</TableCell></TableRow>
      ))}
    </TableBody>
    <TableFooter><TableRow><TableCell className="pl-0">All</TableCell>{report.columns_found.map((c) => <TableCell key={c.key} className={FIGURE}>{report.all.cells[c.key]?.text ?? "–"}</TableCell>)}<TableCell className={`${TOTAL} font-semibold max-md:bg-muted`}>{report.all.total.text}</TableCell></TableRow></TableFooter>
  </Table>
);

/** One saved report, as bars or as its table (#3739). */
export const report: Widget<Shown> = {
  useRead,
  count: ({ saved, report: r }) => (saved && r ? r.lines.length : 0),
  named: ({ saved }) => saved?.name,
  none: ({ report: id }) => (id === "" ? "Select a saved report in the settings of this widget. Reports are saved on the Work page, under Reports." : "Nothing to show. The report is no longer available, or nothing matches it."),
  Show: ({ data: { saved, report: r }, settings, onNavigate }) => {
    if (!saved || !r) return <Nothing>This report is no longer available.</Nothing>;
    const n = Number(settings.n);
    const left = r.lines.length - n;
    return (
      <>
        {settings.as === "table" ? <Figures report={r} n={n} /> : <Bars report={r} n={n} />}
        <PartLink to={toReport(saved)} onNavigate={onNavigate}>{left > 0 ? `Open report, ${plural(left, "more row")}` : "Open report"}</PartLink>
      </>
    );
  },
};
