import { useState, type ReactNode } from "react";
import { ChartColumn, Download, Link2 } from "lucide-react";

import { useLogReport, type Behind, type LogReport, type ReportAsked } from "@/api/portal/hooks/logReport";
import { useLogged, useLogsRead, type Log } from "@/api/portal/hooks/logs";
import { useSavedReports } from "@/api/portal/hooks/savedReports";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import type { Navigate } from "../words";
import { sayClosedReport } from "../logs/closedWords";
import { BehindCard } from "./BehindCard";
import { Failed } from "./Failed";
import { Pickers } from "./Pickers";
import { askedOf, readReport, WORK_ITEMS, writeReport, type ReportLook } from "./reportAddress";
import { SavedReports } from "./SavedReports";
import { ReportTable } from "./ReportTable";
import { useReportFile } from "./useReportFile";

interface Props {
  /** The address, which holds what is chosen. */
  location: string;
  /** The project whose page this is on. Without it, over every project the reader opens. */
  project?: string;
  onNavigate: Navigate;
}

const inCard = (what: React.ReactNode) => <Card className="px-5 py-0">{what}</Card>;

const isOn = (l: Log, project: string) => l.every_project || !l.projects || l.projects.includes(project);

/** The logs there is something to report of: with a project, those it has on, and one that was turned off where it has entries. */
function useReported(project?: string) {
  const read = useLogsRead();
  const all = read.data ?? [];
  const here = useLogged("project", project ?? "", project !== undefined && all.length > 0);
  const held = new Set(here.data?.logs.filter((l) => l.count > 0).map((l) => l.log));
  return { read, pending: read.isPending || here.isLoading, logs: project ? all.filter((l) => isOn(l, project) || held.has(l.key)) : all };
}

/** What is recorded in a logbook, or the work items, by one thing down and one across (#3714, #3739). */
export function Report({ project, ...props }: Props) {
  const { read, pending, logs } = useReported(project);
  if (pending) return inCard(<Loading label="Loading the logbooks" />);
  if (read.isError) return inCard(<NotLoaded what="The logbooks" onRetry={() => void read.refetch()} />);
  return <Chosen {...props} project={project} logs={logs} />;
}

function Chosen({ location, project, onNavigate, logs }: Props & { logs: Log[] }) {
  const at = readReport(location);
  const log = at.log ?? logs[0]?.key ?? WORK_ITEMS;
  // On the page of a project a report is over that project, also once it is saved.
  const look: ReportLook = { ...at, log, project: project ?? at.project };
  const asked = askedOf(look, log);
  const read = useLogReport(asked);
  const report = read.isError ? undefined : read.data;
  // Until the answer to these choices is there, the one before is shown. It says nothing about them.
  const answer = read.isPlaceholderData ? undefined : report;
  const go = (next: ReportLook) => onNavigate(writeReport(location, next), { replace: true });
  return (
    <>
      <Saved look={look} report={answer} project={project} onLook={go}>
        <Button type="button" variant="outline" onClick={() => copyLink(inBase(writeReport(location, at)))}><Link2 aria-hidden />Copy link</Button>
        <Csv asked={asked} report={answer} name={nameOf(log, logs)} />
      </Saved>
      <div className="flex flex-wrap items-end gap-2">
        <Pickers look={at} logs={withThis(log, logs)} log={log} report={read.data} anyProject={!project} onLook={(next) => go({ ...at, ...next })} />
      </div>
      <Answer asked={asked} read={read} saved={at.saved !== undefined} onClear={() => go({ dates: at.dates })} onWithout={(without) => go({ ...at, ...without })} onNavigate={onNavigate} />
    </>
  );
}

const nameOf = (log: string, logs: Log[]) => logs.find((l) => l.key === log)?.label ?? (log === WORK_ITEMS ? "Work items" : log);

/** A link can name a logbook that this reader does not have. */
const withThis = (log: string, logs: Log[]) => (log === WORK_ITEMS || logs.some((l) => l.key === log) ? logs : [...logs, { key: log, label: "Another logbook" }]);

/** The saved reports there are here: on the page of a project, those over it. */
function Saved({ look, report, project, onLook, children }: { look: ReportLook; report?: LogReport; project?: string; onLook: (next: ReportLook) => void; children: ReactNode }) {
  const reports = useSavedReports().data?.filter((r) => !project || r.look.project === project) ?? [];
  // It is saved with the figure and the rows that are shown, so that it stays the same when another field comes first.
  const whole = { ...look, show: look.show ?? report?.show, rows: look.rows ?? report?.rows.key };
  return <SavedReports reports={reports} look={look} whole={whole} project={project} onLook={onLook}>{children}</SavedReports>;
}

function Csv({ asked, report, name }: { asked: ReportAsked; report?: LogReport; name: string }) {
  const { busy, save } = useReportFile();
  return <Button type="button" variant="outline" disabled={!report || report.entries === 0} busy={busy !== "" && "Downloading…"} onClick={() => void save({ ...asked, show: report?.show, currency: report?.currency }, name)}><Download aria-hidden />Download CSV</Button>;
}

interface AnswerProps {
  asked: ReportAsked;
  read: ReturnType<typeof useLogReport>;
  saved: boolean;
  onClear: () => void;
  onWithout: (without: Partial<ReportLook>) => void;
  onNavigate: Navigate;
}

function Answer({ asked, read, saved, onClear, onWithout, onNavigate }: AnswerProps) {
  const again = () => void read.refetch();
  if (read.isError) return inCard(<Failed error={read.error} saved={saved} onAgain={again} onClear={onClear} onWithout={onWithout} />);
  if (!read.data) return inCard(<Loading label="Adding up" onRestart={again} />);
  return <Drawn key={JSON.stringify(asked)} report={read.data} asked={asked} stale={read.isPlaceholderData} onNavigate={onNavigate} />;
}

function Drawn({ report, asked, stale, onNavigate }: { report: LogReport; asked: ReportAsked; stale: boolean; onNavigate: Navigate }) {
  const [open, setOpen] = useState<Behind>();
  if (report.entries === 0) return inCard(asked.log === WORK_ITEMS
    ? <Say icon={ChartColumn} title="No work items match">Choose other dates or another project.</Say>
    : <Say icon={ChartColumn} title="No entries match">Choose other dates or another logbook.</Say>);
  const closed = sayClosedReport(report.closed);
  const same = (b: Behind) => open !== undefined && open.row === b.row && open.column === b.column;
  return (
    <div aria-busy={stale} className={cn("grid grid-cols-[minmax(0,1fr)] gap-3", stale && "opacity-70")}>
      <ReportTable report={report} open={open} onOpen={(b) => setOpen(same(b) ? undefined : b)} />
      {closed && <p className="text-xs text-muted-foreground">{closed}</p>}
      {open && !stale && <BehindCard key={`${open.row}:${open.column}`} report={report} asked={{ ...asked, currency: report.currency ?? asked.currency }} behind={open} onClose={() => setOpen(undefined)} onNavigate={onNavigate} />}
    </div>
  );
}
