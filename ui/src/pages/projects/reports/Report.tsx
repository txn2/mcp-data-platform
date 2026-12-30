import { useState } from "react";
import { ChartColumn, Download, Link2, SearchX } from "lucide-react";

import { useLogReport, type Behind, type LogReport, type ReportAsked } from "@/api/portal/hooks/logReport";
import { useLogged, useLogsRead, type Log } from "@/api/portal/hooks/logs";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { capital } from "../work/workWords";
import type { Navigate } from "../words";
import { BehindCard } from "./BehindCard";
import { Pickers } from "./Pickers";
import { askedOf, readReport, writeReport, type ReportLook } from "./reportAddress";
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

/** What is recorded in a log, by one thing down and one across (#3714). */
export function Report({ project, ...props }: Props) {
  const { read, pending, logs } = useReported(project);
  if (pending) return inCard(<Loading label="Loading the logs" />);
  if (read.isError) return inCard(<NotLoaded what="The logs" onRetry={() => void read.refetch()} />);
  if (logs.length === 0) return inCard(<Say icon={ChartColumn} title="Nothing to report">{project ? "This project has no log." : "No project that you can open has a log."}</Say>);
  return <Chosen {...props} project={project} logs={logs} />;
}

function Chosen({ location, project, onNavigate, logs }: Props & { logs: Log[] }) {
  const look = readReport(location);
  const log = look.log ?? logs[0]!.key;
  const asked = askedOf(look, log, project);
  const read = useLogReport(asked);
  const { busy, save } = useReportFile();
  const go = (next: ReportLook) => onNavigate(writeReport(location, next), { replace: true });
  const report = read.data;
  const known = logs.some((l) => l.key === log);
  return (
    <>
      <div className="flex flex-wrap items-end gap-2">
        <Pickers look={look} logs={known ? logs : [...logs, { ...logs[0]!, key: log, label: "Another log" }]} log={log} report={report} anyProject={!project} onLook={(next) => go({ ...look, ...next })} />
        <span className="flex flex-wrap gap-2 md:ml-auto">
          <Button type="button" variant="outline" onClick={() => copyLink(inBase(writeReport(location, look)))}><Link2 aria-hidden />Copy link</Button>
          <Button type="button" variant="outline" disabled={!report || report.entries === 0} busy={busy !== "" && "Downloading…"} onClick={() => void save({ ...asked, show: report?.show, currency: report?.currency }, logs.find((l) => l.key === log)?.label ?? log)}><Download aria-hidden />Download CSV</Button>
        </span>
      </div>
      {report && !read.isError && <Drawn key={JSON.stringify(asked)} report={report} asked={asked} stale={read.isPlaceholderData} onNavigate={onNavigate} />}
      {!report && !read.isError && inCard(<Loading label="Adding up the entries" onRestart={() => void read.refetch()} />)}
      {read.isError && inCard(<Failed error={read.error} onAgain={() => void read.refetch()} onClear={() => go({ dates: look.dates })} onSmaller={() => go({ ...look, rows: undefined, columns: undefined, currency: undefined })} />)}
    </>
  );
}

/** A link can name a log, a field or a project that this reader does not have, or that is gone. */
function Failed({ error, onAgain, onClear, onSmaller }: { error: Error & { status?: number }; onAgain: () => void; onClear: () => void; onSmaller: () => void }) {
  // The server says what is wrong with the choices, such as more rows than it answers.
  if (error.status === 400) return <Say error icon={ChartColumn} title="This report cannot be shown" actions={<Button type="button" onClick={onSmaller}>Show it by person</Button>}>{capital(error.message)}</Say>;
  if (![403, 404].includes(error.status ?? 0)) return <NotLoaded what="The report" onRetry={onAgain} />;
  return (
    <Say error icon={SearchX} title="This report is not available" actions={<Button type="button" onClick={onClear}>Start with another report</Button>}>
      A log, field or project in the link no longer exists, or you do not have access to it.
    </Say>
  );
}

function Drawn({ report, asked, stale, onNavigate }: { report: LogReport; asked: ReportAsked; stale: boolean; onNavigate: Navigate }) {
  const [open, setOpen] = useState<Behind>();
  if (report.entries === 0) return inCard(<Say icon={ChartColumn} title="No entries match">Choose other dates or another log.</Say>);
  const same = (b: Behind) => open !== undefined && open.row === b.row && open.column === b.column;
  return (
    <div aria-busy={stale} className={cn("grid grid-cols-[minmax(0,1fr)] gap-3", stale && "opacity-70")}>
      <ReportTable report={report} open={open} onOpen={(b) => setOpen(same(b) ? undefined : b)} />
      {open && !stale && <BehindCard key={`${open.row}:${open.column}`} report={report} asked={{ ...asked, currency: report.currency ?? asked.currency }} behind={open} onClose={() => setOpen(undefined)} onNavigate={onNavigate} />}
    </div>
  );
}
