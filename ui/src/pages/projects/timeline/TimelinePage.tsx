import { useState } from "react";
import { History, SearchX } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { useTimelineOffered, useTimelineLines, type TimelineAsked, type TimelineLines, type TimelineOffered } from "@/api/portal/hooks/projectTimeline";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { sayCount, sayHour } from "@/lib/values";
import { useMe } from "../work/usePeople";
import type { PartProps } from "../words";
import { TimeDrawing } from "./TimeDrawing";
import { TimeList } from "./TimeList";
import { useSaidLook } from "./timeAsked";
import { TimeTools } from "./TimeTools";
import { askedOf, dayStart, isNarrowed, NO_FILTERS, readLook, sayDay, saySpan, spanOf, spanWords, writeLook, type ChosenCell, type TimeLook } from "./timeWords";

/** What happened to a project and its work, by time and as a list (#3322). */
export function TimelinePage(props: PartProps) {
  const { project, location } = props;
  const look = readLook(location);
  const { from, to } = askedOf(look);
  const offered = useTimelineOffered(project.id, { from, to, sub: look.sub });
  if (offered.data) return <Loaded {...props} look={look} offered={offered.data} />;
  if (offered.isError) return <NotLoaded what="The timeline" still="Nothing has changed." onRetry={() => void offered.refetch()} />;
  return <Card className="px-3.5 py-3"><LoadingRows rows={8} /></Card>;
}

function Loaded(props: PartProps & { look: TimeLook; offered: TimelineOffered }) {
  const { project, look, offered } = props;
  return offered.all <= 1 && !look.sub ? <OnlyMade project={project.id} /> : <Drawn {...props} />;
}

/** The address of what is shown, and the way back after looking closer. */
function useLook(location: string, look: TimeLook, onNavigate: PartProps["onNavigate"]) {
  const [out, setOut] = useState<TimeLook[]>([]);
  const last = out[out.length - 1];
  const go = (next: TimeLook) => onNavigate(writeLook(location.split(/[?#]/)[0]!, next), { replace: true });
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
function shownSpan(look: TimeLook, first?: string) {
  const { from = first ? dayStart(0, new Date(first)) : undefined, to } = spanOf(look);
  return from ? { from, to } : null;
}

/** What is listed under the drawing: all of it, or one cell. */
const ofCell = (asked: TimelineAsked, cell: ChosenCell | null) => (cell ? { ...asked, kinds: [cell.kind], ...spanWords({ from: new Date(cell.from), to: new Date(cell.to) }) } : asked);

const nothingIn = (page?: TimelineLines) => page !== undefined && page.sum.changes + page.sum.runs === 0;

function Drawn({ project, location, onNavigate, look, offered }: PartProps & { look: TimeLook; offered: TimelineOffered }) {
  const phone = useIsMobile();
  const { onLook, onCloser, onOut } = useLook(location, look, onNavigate);
  const view = look.view || (phone ? "log" : "time");
  const asked = askedOf(look);
  const cell = view === "time" ? look.cell : null;
  const span = shownSpan(look, offered.first_at);
  const lines = useTimelineLines(project.id, asked, look.runs);
  const page = lines.data?.pages[0];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <TimeTools project={project.id} look={look} view={view} phone={phone} span={span} offered={offered} hasSubs={project.sub_projects.length > 0} onLook={onLook} onOut={onOut} />
      {nothingIn(page) && !lines.isPlaceholderData ? <Nothing look={look} span={span} offered={offered} phone={phone} onLook={onLook} /> : (
        <>
          {view === "time" && <TimeDrawing project={project.id} asked={asked} cell={cell} phone={phone} onCell={(c) => onLook({ cell: c })} onCloser={onCloser} />}
          <Kept first={offered.first_at} span={span} days={page?.runs_kept_days} searched={page?.searched} />
          <TimeList project={project.id} asked={ofCell(asked, cell)} cell={cell} runs={look.runs} plain={!isNarrowed(look)} admin={["admin", ""].includes(project.role)} onRuns={(runs) => onLook({ runs })} onWhole={() => onLook({ cell: null })} onNavigate={onNavigate} />
        </>
      )}
    </div>
  );
}

/** What the time that is shown cannot hold. */
function Kept({ first, span, days, searched }: { first?: string; span: { from: Date; to: Date } | null; days?: number; searched?: number }) {
  if (!span) return null;
  const made = first ? dayStart(0, new Date(first)) : null;
  const runsFrom = days ? dayStart(-days) : null;
  return (
    <>
      {made && span.from < made && <p className="text-xs text-muted-foreground">The first change is from {sayDay(made)}, so nothing is shown before.</p>}
      {runsFrom && span.from < runsFrom && <p className="text-xs text-muted-foreground">Runs are kept for {sayCount(days!)} days, so there are none before {sayDay(runsFrom)}. Everything else is kept.</p>}
      {searched && <p className="text-xs text-muted-foreground">Only the newest {sayCount(searched)} changes of this time were searched. Choose a shorter time to search all of it.</p>}
    </>
  );
}

function whenElse({ before_at: before, first_at: first }: TimelineOffered): string {
  if (before) return `The newest change before it is from ${sayDay(new Date(before))}.`;
  return first ? `The first change is from ${sayDay(new Date(first))}.` : "";
}

function Nothing({ look, span, offered, phone, onLook }: { look: TimeLook; span: { from: Date; to: Date } | null; offered: TimelineOffered; phone: boolean; onLook: (more: Partial<TimeLook>) => void }) {
  const narrowed = isNarrowed(look);
  const said = useSaidLook(look, offered, phone).map((s) => s.label);
  const time = span ? saySpan(span.from, span.to) : "Since the start";
  const word = look.q.trim().slice(0, 60);
  const all = look.range !== "all" && <Button type="button" variant={narrowed ? "outline" : "default"} onClick={() => onLook({ range: "all", cell: null })}>Look since the start</Button>;
  return (
    <Card className="px-3.5 py-3">
      {narrowed
        ? <Say icon={SearchX} title="Nothing fits" actions={<><Button type="button" onClick={() => onLook({ ...NO_FILTERS, cell: null })}>Leave out the filters</Button>{all}</>}>{[word && `“${word}”`, ...said, time].filter(Boolean).join(", ")}.</Say>
        : <Say icon={History} title="Nothing happened in this time" actions={all}>{whenElse(offered)}</Say>}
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
      <Say icon={History} title="Nothing has changed since it was created">{who && `${who} created this project on ${sayDay(new Date(line!.at))} at ${sayHour(new Date(line!.at))}. `}Every release, run, page and change to its work shows here as it happens.</Say>
    </Card>
  );
}
