import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import { useName, useNames } from "@/api/portal/hooks/names";
import { useTimelineRuns, type RunDay, type TimelineLine, type TimelinePart, type TimelineRun } from "@/api/portal/hooks/projectTimeline";
import { Marked } from "@/components/patterns/Marked";
import { PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { AuthImg } from "@/components/AuthImg";
import { contentOf } from "@/lib/filePlace";
import { inApp, wayOf } from "@/lib/inApp";
import { sayCount, sayDate, sayHour } from "@/lib/values";
import { LinkTo } from "../parts";
import type { Navigate } from "../words";
import { kindOf, peopleIn, withNames } from "./timeWords";

interface LineProps {
  line: TimelineLine;
  /** What is looked for, marked where it stands. */
  typed: string;
  project: string;
  sub: boolean;
  onNavigate: Navigate;
}

const LINK = "inline min-h-6 font-medium text-link wrap-anywhere hover:underline max-md:py-2";
/** Of a line that is one link: on a phone all of the line is pressed. */
const COVERS = "max-md:after:absolute max-md:after:inset-0 max-md:after:content-['']";
const WHOLE = `${LINK} ${COVERS}`;
/** What leads to another site, which a line of a notification can. It is drawn as what leads nowhere is, and says where it opens. */
const AWAY = `font-medium wrap-anywhere hover:underline ${COVERS}`;

/** One thing that happened, or what an automation ran on a day. */
export function TimeLine(props: LineProps) {
  const { line } = props;
  const { label, icon: Icon } = kindOf(line.kind);
  const beside = [line.project !== props.project && !line.whole && `In the sub-project “${line.project_name}”`, line.before_link && "Before the item was added to the project"].filter(Boolean).join(". ");
  return (
    <li tabIndex={-1} data-line className={`grid grid-cols-[4.5rem_1.25rem_minmax(0,1fr)] gap-x-2 border-t py-2 outline-none max-md:grid-cols-[auto_1fr] ${line.whole ? "max-md:relative" : ""}`}>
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
  return (
    <>
      <p className="wrap-anywhere">
        {!line.whole && <Who line={line} onNavigate={onNavigate} />}
        {line.agent && <span className="text-muted-foreground"> with an assistant</span>}{" "}
        {line.said?.map((p, i) => <Part key={i} part={p} typed={typed} link={line.whole ? WHOLE : LINK} onNavigate={onNavigate} />)}
      </p>
      {line.note && <Note text={line.note} typed={typed} />}
      {line.pictures && <Pictures of={line.pictures} />}
      {line.versions && <Versions of={line.versions} count={line.version_count} onNavigate={onNavigate} />}
    </>
  );
}

/** What was written with a change, or how a comment begins, with the names of the people in it. */
function Note({ text, typed }: { text: string; typed: string }) {
  const [all, setAll] = useState(false);
  const names = useNames(peopleIn(text));
  const said = withNames(text, names);
  const long = said.length > LONG;
  return (
    <>
      <p className={`whitespace-pre-line text-muted-foreground wrap-anywhere ${long && !all ? "line-clamp-3" : ""}`}>“<Marked text={said} find={typed} />”</p>
      {long && <Button type="button" variant="link" className="relative -ml-1 px-1 md:h-6" onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </>
  );
}

/** A person, the automation that did it by its own name, or the portal itself. */
function Who({ line: { actor, automation }, onNavigate }: Pick<LineProps, "line" | "onNavigate">) {
  if (automation) return inApp(automation.path) ? <LinkTo to={inApp(automation.path)} onNavigate={onNavigate} className={LINK}>{automation.name}</LinkTo> : <b className="font-semibold">{automation.name}</b>;
  return <b className="font-semibold">{actor ? <PersonName email={actor} /> : "This portal"}</b>;
}

const Pictures = ({ of }: { of: NonNullable<TimelineLine["pictures"]> }) => (
  <span className="mt-1 flex flex-wrap gap-1.5">{of.map((p) => <AuthImg key={p.resource_id} src={contentOf(p)} alt={p.name} loading="lazy" className="h-16 max-w-40 rounded-sm border object-cover" />)}</span>
);

/** The versions of one thing saved on one day, behind their number. */
function Versions({ of, count = of.length, onNavigate }: { of: NonNullable<TimelineLine["versions"]>; count?: number; onNavigate: Navigate }) {
  const [open, setOpen] = useState(false);
  const [all, setAll] = useState(false);
  const shown = all ? of : of.slice(0, FEW);
  return (
    <>
      <Button type="button" variant="link" className="-ml-1 px-1 md:h-6" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide versions" : "Show versions"}</Button>
      {open && (
        <ul className="border-l-2 pl-3">
          {shown.map((v) => <li key={v.name} className="flex flex-wrap items-baseline gap-x-2 py-0.5"><span className="text-muted-foreground tabular-nums">{sayHour(new Date(v.at))}</span>{inApp(v.path) ? <LinkTo to={inApp(v.path)} onNavigate={onNavigate} className={LINK}>{v.name}</LinkTo> : v.name}</li>)}
          {of.length > shown.length && <li><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(true)}>Show all {sayCount(of.length)}</Button></li>}
          {of.length === shown.length && count > of.length && <li className="text-xs text-muted-foreground">These are {sayCount(of.length)} of {sayCount(count)} versions.</li>}
        </ul>
      )}
    </>
  );
}

function Part({ part, typed, link, onNavigate }: { part: TimelinePart; typed: string; link: string; onNavigate: Navigate }) {
  if (part.person) return <PersonName email={part.person} you="you" />;
  if (part.day) return <>{sayDate(new Date(`${part.day}T12:00:00`))}</>;
  if (!part.name) return <>{part.text}</>;
  const name = <><Marked text={part.name} find={typed} />{part.detail && `, ${part.detail}`}</>;
  const { path, href, host } = wayOf(part.path);
  if (path) return <LinkTo to={path} onNavigate={onNavigate} className={link}>{name}</LinkTo>;
  if (!host) return <b className="font-medium">{name}</b>;
  return <a href={href} target="_blank" rel="noopener noreferrer" title={`Opens ${host} in a new tab`} className={AWAY}>{name}</a>;
}

/** "ran 25 times. 3 failed, 9:00 AM to 11:00 AM" */
function sayFailed({ runs, failed, failed_from: from, failed_to: to }: RunDay): string {
  if (failed === 0) return "";
  const said = failed === runs ? (failed === 1 ? "Failed" : "All failed") : `${sayCount(failed)} failed`;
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
const HOW: Record<string, string> = { schedule: "Scheduled", event: "Started by an event", watch: "Started by a change" };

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
      {inApp(runs.path) && <LinkTo to={inApp(runs.path)} onNavigate={onNavigate} className="text-xs text-link max-md:inline-flex max-md:min-h-11 max-md:items-center">Open automation</LinkTo>}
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
      {inApp(path) ? <LinkTo to={inApp(path)} onNavigate={onNavigate} className={LINK}>{hour}</LinkTo> : hour}
      <span className={status === "failed" ? "font-medium text-destructive" : "text-muted-foreground"}>{STATES[status] ?? "Not finished"}</span>
      {why && <span className="text-muted-foreground wrap-anywhere">{why}</span>}
      {how && <span className="text-muted-foreground">{how}</span>}
    </>
  );
}
