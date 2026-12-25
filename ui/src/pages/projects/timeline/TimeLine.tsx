import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { useTimelineRuns, type RunDay, type TimelineLine, type TimelinePart, type TimelineRun } from "@/api/portal/hooks/projectTimeline";
import { Marked } from "@/components/patterns/Marked";
import { PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { inApp } from "@/lib/inApp";
import { sayCount, sayDate, sayHour } from "@/lib/values";
import { LinkTo } from "../parts";
import type { Navigate } from "../words";
import { kindOf } from "./timeWords";

interface LineProps {
  line: TimelineLine;
  /** What is looked for, marked where it stands. */
  typed: string;
  project: string;
  sub: boolean;
  onNavigate: Navigate;
}

const LINK = "inline min-h-6 font-medium text-link wrap-anywhere hover:underline max-md:py-2";

/** One thing that happened, or what an automation ran on a day. */
export function TimeLine(props: LineProps) {
  const { line } = props;
  const { label, icon: Icon } = kindOf(line.kind);
  const beside = [line.project !== props.project && `In the sub-project “${line.project_name}”`, line.before_link && "Before this item was added to the project"].filter(Boolean).join(". ");
  return (
    <li tabIndex={-1} data-line className="grid grid-cols-[4.5rem_1.25rem_minmax(0,1fr)] gap-x-2 border-t py-2 outline-none max-md:grid-cols-[auto_1fr]">
      <span className="text-xs text-muted-foreground tabular-nums md:pt-0.5">{!line.runs && <time dateTime={line.at}>{sayHour(new Date(line.at))}</time>}</span>
      <span title={label} className={line.runs ? "max-md:col-start-1 max-md:row-start-1" : ""}><Icon aria-hidden className="size-4 text-muted-foreground" /><span className="sr-only">{label}: </span></span>
      <div className="min-w-0 max-md:col-span-2">
        {line.runs ? <Runs {...props} runs={line.runs} /> : <Change {...props} />}
        {beside && <p className="text-xs text-muted-foreground wrap-anywhere">{beside}</p>}
      </div>
    </li>
  );
}

const LONG = 260;

function Change({ line, typed, onNavigate }: LineProps) {
  const [all, setAll] = useState(false);
  const { note = "" } = line;
  const long = note.length > LONG;
  return (
    <>
      <p className="wrap-anywhere">
        <b className="font-semibold">{line.actor ? <PersonName email={line.actor} /> : "This portal"}</b>
        {line.agent && <span className="text-muted-foreground"> with an assistant</span>}{" "}
        {line.said.map((p, i) => <Part key={i} part={p} typed={typed} onNavigate={onNavigate} />)}
      </p>
      {note && <p className={`whitespace-pre-line text-muted-foreground wrap-anywhere ${long && !all ? "line-clamp-3" : ""}`}>“<Marked text={note} find={typed} />”</p>}
      {long && <Button type="button" variant="link" className="-ml-1 px-1 md:h-6" onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </>
  );
}

function Part({ part, typed, onNavigate }: { part: TimelinePart; typed: string; onNavigate: Navigate }) {
  if (part.person) return <PersonName email={part.person} you="you" />;
  if (part.day) return <>{sayDate(new Date(`${part.day}T12:00:00`))}</>;
  if (!part.name) return <>{part.text}</>;
  const name = <><Marked text={part.name} find={typed} />{part.detail && `, ${part.detail}`}</>;
  return part.path ? <LinkTo to={inApp(part.path)} onNavigate={onNavigate} className={LINK}>{name}</LinkTo> : <b className="font-medium">{name}</b>;
}

/** "ran 25 times. 3 failed, 9:00 AM to 11:00 AM" */
function sayFailed({ runs, failed, failed_from: from, failed_to: to }: RunDay): string {
  if (failed === 0) return "";
  const said = failed === runs ? (failed === 1 ? "It failed" : "All failed") : `${sayCount(failed)} failed`;
  if (runs === 1 || !from || !to) return said;
  const [a, b] = [sayHour(new Date(from)), sayHour(new Date(to))];
  return `${said}, ${a === b ? `at ${a}` : `${a} to ${b}`}`;
}

function Runs({ line, runs, typed, project, sub, onNavigate }: LineProps & { runs: RunDay }) {
  const [open, setOpen] = useState(false);
  const Arrow = open ? ChevronDown : ChevronRight;
  const failed = sayFailed(runs);
  return (
    <>
      <Button type="button" variant="ghost" wrap className="-ml-1.5 h-auto justify-start gap-1 px-1.5 py-0 text-left font-normal max-md:min-h-11" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Arrow aria-hidden className="size-3.5 self-start mt-0.5" />
        <span className="wrap-anywhere"><b className="font-semibold"><Marked text={runs.name} find={typed} /></b> ran {runs.runs === 1 ? `once, at ${sayHour(new Date(runs.first_at ?? line.at))}` : `${sayCount(runs.runs)} times`}{failed && <>. <span className="font-medium text-destructive">{failed}</span></>}</span>
      </Button>
      {open && <RunList project={project} runs={runs} sub={sub} onNavigate={onNavigate} />}
    </>
  );
}

const FEW = 5;
const HOW: Record<string, string> = { schedule: "On its schedule", event: "Started by an event", watch: "Started by a change it watches" };

function RunList({ project, runs, sub, onNavigate }: { project: string; runs: RunDay; sub: boolean; onNavigate: Navigate }) {
  const read = useTimelineRuns(project, runs, sub);
  const [all, setAll] = useState(false);
  if (read.isError) return <p role="alert" className="text-destructive">The runs could not be loaded. <Button type="button" variant="link" size="text" onClick={() => void read.refetch()}>Try again</Button></p>;
  if (!read.data) return <p role="status" className="text-muted-foreground">Loading the runs…</p>;
  const { runs: list, total } = read.data;
  const shown = all ? list : list.slice(0, FEW);
  return (
    <>
      <ul className="border-l-2 pl-3">{shown.map((r) => <li key={r.id} className="flex flex-wrap items-baseline gap-x-2 py-0.5"><Run run={r} onNavigate={onNavigate} /></li>)}</ul>
      {list.length > shown.length && <Button type="button" variant="link" className="px-1" onClick={() => setAll(true)}>Show all {sayCount(list.length)}</Button>}
      {all && total > list.length && <p className="text-xs text-muted-foreground">These are {sayCount(list.length)} of {sayCount(total)} runs.</p>}
      {runs.path && <LinkTo to={inApp(runs.path)} onNavigate={onNavigate} className="text-xs text-link max-md:inline-flex max-md:min-h-11 max-md:items-center">Open the automation</LinkTo>}
    </>
  );
}

const STATES: Record<string, string> = { failed: "Failed", succeeded: "Done", running: "Running", canceled: "Stopped" };

function Run({ run: { at, path, status, why, started = "", by }, onNavigate }: { run: TimelineRun; onNavigate: Navigate }) {
  const name = useName(by) || by;
  const hour = sayHour(new Date(at));
  const how = name ? `Started by ${name}` : HOW[started];
  return (
    <>
      {path ? <LinkTo to={inApp(path)} onNavigate={onNavigate} className={LINK}>{hour}</LinkTo> : hour}
      <span className={status === "failed" ? "font-medium text-destructive" : "text-muted-foreground"}>{STATES[status] ?? "Not finished"}</span>
      {why && <span className="text-muted-foreground wrap-anywhere">{why}</span>}
      {how && <span className="text-muted-foreground">{how}</span>}
    </>
  );
}
