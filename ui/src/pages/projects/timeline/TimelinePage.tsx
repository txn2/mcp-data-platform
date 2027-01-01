import { useState } from "react";
import { History, SearchX } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import { MINE, useTimelineOffered, useTimelineLines, useTimelinePlanned, type TimelineAsked, type TimelineLines, type TimelineOffered, type TimelinePlanned } from "@/api/portal/hooks/projectTimeline";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { sayCount, sayHour } from "@/lib/values";
import { DateSheet } from "../dates/DateSheet";
import { useAsked } from "../frame/useAsked";
import { useMe } from "../work/usePeople";
import type { PartProps } from "../words";
import { ComingUp } from "./ComingUp";
import { TimeDrawing } from "./TimeDrawing";
import { TimeList } from "./TimeList";
import { useSaidLook } from "./timeAsked";
import { TimeTools } from "./TimeTools";
import { askedOf, dayStart, isNarrowed, NO_FILTERS, readLook, sayDay, saySpan, spanOf, spanWords, writeLook, type ChosenCell, type TimeLook } from "./timeWords";

/** What happened to a project and its work, by time and as a list (#3322). */
export function TimelinePage({ project, may, location, onNavigate }: PartProps) {
  const { asked, close } = useAsked(location, onNavigate);
  const [date, setDate] = useState<ProjectDate | null>(null);
  const shut = () => { setDate(null); if (asked) close(); };
  return (
    <>
      <Timeline of={{ id: project.id, hasSubs: project.sub_projects.length > 0, admin: ["admin", ""].includes(project.role) }} location={location} onDate={may.write ? setDate : undefined} onNavigate={onNavigate} none={<OnlyMade project={project.id} />} />
      {may.write && (date || asked === "date") && <DateSheet project={project.id} date={date ?? undefined} onClose={shut} />}
    </>
  );
}

interface TimelineProps {
  /** Whose it is: a project, or MINE for the reader. */
  of: { id: string; hasSubs: boolean; admin: boolean };
  location: string;
  onDate?: (date: ProjectDate) => void;
  onNavigate: PartProps["onNavigate"];
  /** Shown where nothing ever happened and nothing is planned. */
  none: React.ReactNode;
}

/** What happened and what is planned, of a project or of the reader (#3598). */
export function Timeline(props: TimelineProps) {
  const { of, location, none } = props;
  const look = readLook(location);
  const { from, to } = askedOf(look);
  const offered = useTimelineOffered(of.id, { from, to, sub: look.sub });
  if (!offered.data) return offered.isError ? <NotLoaded what="The timeline" onRetry={() => void offered.refetch()} /> : <Card className="px-3.5 py-3"><LoadingRows rows={8} /></Card>;
  const { all, planned_to: planned } = offered.data;
  // A project starts with one change: that it was created.
  const least = of.id === MINE ? 0 : 1;
  return all <= least && !planned && (look.sub || !of.hasSubs) ? none : <Drawn {...props} look={look} offered={offered.data} />;
}

/** The address of what is shown, and the way back after looking closer. */
function useLook(location: string, look: TimeLook, onNavigate: PartProps["onNavigate"]) {
  const [out, setOut] = useState<TimeLook[]>([]);
  const last = out[out.length - 1];
  const [, hash] = location.split("#");
  const go = (next: TimeLook) => onNavigate(writeLook(location.split(/[?#]/)[0]!, next) + (hash ? `#${hash}` : ""), { replace: true });
  return {
    onLook: (more: Partial<TimeLook>) => {
      if ("range" in more) setOut([]);
      go({ ...look, ...more });
    },
    onCloser: (from: Date, to: Date) => {
      setOut([...out, look]);
      go({ ...look, range: "own", ...spanWords({ from, to }), cell: null });
    },
    onOut: last && (() => { go(last); setOut(out.slice(0, -1)); }),
  };
}

/** The time that is shown, once it is known where it starts. */
function shownSpan(look: TimeLook, first?: string, planned?: string) {
  const { from = first ? dayStart(0, new Date(first)) : undefined, to } = spanOf(look, planned);
  return from ? { from, to } : null;
}

/** What is listed under the drawing: all of it, or one cell. */
const ofCell = (asked: TimelineAsked, cell: ChosenCell | null) => (cell ? { ...asked, kinds: [cell.kind], ...spanWords({ from: new Date(cell.from), to: new Date(cell.to) }) } : asked);

/** Whether nothing happened and nothing is planned in the time that is shown. */
const isEmpty = (page?: TimelineLines, planned?: TimelinePlanned) => page !== undefined && page.sum.changes + page.sum.runs === 0 && planned !== undefined && planned.lines.length + planned.dates.length === 0;

function Drawn({ of: { id, hasSubs, admin }, location, onDate, onNavigate, look, offered }: TimelineProps & { look: TimeLook; offered: TimelineOffered }) {
  const phone = useIsMobile();
  const { onLook, onCloser, onOut } = useLook(location, look, onNavigate);
  const view = look.view || (phone ? "log" : "time");
  const asked = askedOf(look, offered.planned_to);
  const cell = view === "time" ? look.cell : null;
  const span = shownSpan(look, offered.first_at, offered.planned_to);
  const lines = useTimelineLines(id, asked, look.runs);
  const planned = useTimelinePlanned(id, asked);
  const page = lines.data?.pages[0];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <TimeTools project={id} look={look} view={view} phone={phone} span={span} offered={offered} hasSubs={hasSubs} onLook={onLook} onOut={onOut} />
      {isEmpty(page, planned.data) && !lines.isPlaceholderData ? <Nothing look={look} span={span} offered={offered} phone={phone} onLook={onLook} /> : (
        <>
          {view === "time" && <TimeDrawing project={id} asked={asked} planned={planned.data} cell={cell} phone={phone} onCell={(c) => onLook({ cell: c })} onCloser={onCloser} onDate={onDate} onNavigate={onNavigate} />}
          <Kept first={offered.first_at} span={span} page={page} />
          <Ahead planned={planned} hidden={cell !== null} project={id} onNavigate={onNavigate} />
          <TimeList project={id} asked={ofCell(asked, cell)} cell={cell} runs={look.runs} plain={!isNarrowed(look)} admin={admin} onRuns={(runs) => onLook({ runs })} onWhole={() => onLook({ cell: null })} onNavigate={onNavigate} />
        </>
      )}
    </div>
  );
}

/** What is next, or that it could not be loaded, which the drawing cannot say of the rows it lacks. */
function Ahead({ planned, hidden, project, onNavigate }: { planned: ReturnType<typeof useTimelinePlanned>; /** One cell of the drawing is listed. */ hidden: boolean; project: string; onNavigate: PartProps["onNavigate"] }) {
  if (planned.isLoadingError) return <NotLoaded small what="Planned work and dates" still="The changes below are complete." onRetry={() => void planned.refetch()} />;
  return !hidden && planned.data && <ComingUp planned={planned.data} project={project} onNavigate={onNavigate} />;
}

/** What the time that is shown cannot hold. */
function Kept({ first, span, page }: { first?: string; span: { from: Date; to: Date } | null; page?: TimelineLines }) {
  if (!span) return null;
  const { runs_kept_days: days, searched } = page ?? {};
  const made = first ? dayStart(0, new Date(first)) : null;
  const runsFrom = days ? dayStart(-days) : null;
  return (
    <>
      {made && span.from < made && <p className="text-xs text-muted-foreground">The first change was on {sayDay(made)}.</p>}
      {runsFrom && span.from < runsFrom && <p className="text-xs text-muted-foreground">Runs are kept for {sayCount(days!)} days. Runs before {sayDay(runsFrom)} are not shown.</p>}
      {searched && <p className="text-xs text-muted-foreground">Only the latest {sayCount(searched)} changes of this period were searched. Select a shorter period to search all changes.</p>}
    </>
  );
}

function whenElse({ before_at: before, first_at: first }: TimelineOffered): string {
  if (before) return `The previous change was on ${sayDay(new Date(before))}.`;
  return first ? `The first change was on ${sayDay(new Date(first))}.` : "";
}

function Nothing({ look, span, offered, phone, onLook }: { look: TimeLook; span: { from: Date; to: Date } | null; offered: TimelineOffered; phone: boolean; onLook: (more: Partial<TimeLook>) => void }) {
  const narrowed = isNarrowed(look);
  const said = useSaidLook(look, offered, phone).map((s) => s.label);
  const time = span ? saySpan(span.from, span.to) : "All time";
  const word = look.q.trim().slice(0, 60);
  const all = look.range !== "all" && <Button type="button" variant={narrowed ? "outline" : "default"} onClick={() => onLook({ range: "all", cell: null })}>Show all time</Button>;
  return (
    <Card className="px-3.5 py-3">
      {narrowed
        ? <Say icon={SearchX} title="No matches" actions={<><Button type="button" onClick={() => onLook({ ...NO_FILTERS, cell: null })}>Clear filters</Button>{all}</>}>{[word && `“${word}”`, ...said, time].filter(Boolean).join(", ")}.</Say>
        : <Say icon={History} title="No changes in this period" actions={all}>{whenElse(offered)}</Say>}
    </Card>
  );
}

/** A project in which nothing happened but its creation. */
function OnlyMade({ project }: { project: string }) {
  const me = useMe();
  const { data } = useTimelineLines(project, askedOf({ ...readLook(""), range: "all" }), false);
  const line = data?.pages[0]?.lines[0];
  const name = useName(line?.actor) || line?.actor;
  const who = line?.actor?.toLowerCase() === me ? "You" : name;
  return (
    <Card className="px-3.5 py-3">
      <Say icon={History} title="No changes yet">{who && `${who} created this project on ${sayDay(new Date(line!.at))} at ${sayHour(new Date(line!.at))}. `}Releases, runs, page edits, comments and work item changes appear here.</Say>
    </Card>
  );
}
