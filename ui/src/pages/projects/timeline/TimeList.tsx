import { useEffect, useRef, useState } from "react";
import { Copy } from "lucide-react";

import { LINES_AT_MOST, MINE, readLines, useTimelineLines, type TimelineAsked, type TimelineLine, type TimelineSum } from "@/api/portal/hooks/projectTimeline";
import { useReadNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { dayHeading } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import type { Navigate } from "../words";
import { TimeLine } from "./TimeLine";
import { asText } from "./timeCopy";
import { kindOf, peopleIn, saySpan, saySum, type ChosenCell } from "./timeWords";

interface ListProps {
  project: string;
  asked: TimelineAsked;
  cell: ChosenCell | null;
  /** Runs without a problem too. */
  runs: boolean;
  /** Nothing is left out by a filter. */
  plain: boolean;
  admin: boolean;
  onRuns: (runs: boolean) => void;
  onWhole: () => void;
  onNavigate: Navigate;
}

/** Every change in the time that is shown, day by day, the newest first. */
export function TimeList(props: ListProps) {
  const { project, asked, cell, runs, onWhole } = props;
  const list = useTimelineLines(project, asked, runs);
  const heading = useRef<HTMLHeadingElement>(null);
  const place = cell ? `${cell.kind}:${cell.from}` : "";
  const was = useRef(place);
  useEffect(() => {
    if (place && place !== was.current) heading.current?.scrollIntoView?.({ block: "nearest" });
    was.current = place;
  }, [place]);
  const sum = list.data?.pages[0]?.sum;
  const title = cell ? `${kindOf(cell.kind).label}, ${saySpan(new Date(cell.from), new Date(cell.to))}` : project === MINE ? "Notifications" : "Activity";
  return (
    <Card role="region" aria-label="Changes" className="gap-2 px-3.5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 ref={heading} tabIndex={-1} className="scroll-mt-20 font-semibold outline-none">{title} {sum && !list.isPlaceholderData && <Sum sum={sum} one={project === MINE ? "notification" : "change"} />}</h2>
        <span className="flex items-center gap-2">
          {cell && <Button type="button" variant="link" onClick={onWhole}>Show all types</Button>}
          <CopyList project={project} asked={asked} runs={runs} />
        </span>
      </div>
      <Lines {...props} list={list} />
    </Card>
  );
}

function Sum({ sum, one }: { sum: TimelineSum; one: string }) {
  const { text, failed } = saySum(sum, one);
  return <span role="status" className="text-xs font-normal text-muted-foreground">{text}{text && failed && ", "}{failed && <span className="font-semibold text-destructive">{failed}</span>}</span>;
}

function Lines({ list, project, asked, cell, runs, plain, admin, onRuns, onNavigate }: ListProps & { list: ReturnType<typeof useTimelineLines> }) {
  if (list.isLoadingError) return <NotLoaded small what={cell ? "These changes" : "The list"} onRetry={() => void list.refetch()} />;
  if (!list.data || list.isPlaceholderData) return <LoadingRows rows={5} />;
  const { pages } = list.data;
  const lines = pages.flatMap((p) => p.lines);
  const { total, quiet_runs: quiet } = pages[0]!;
  const days = byDay(lines);
  return (
    <>
      <QuietRuns n={quiet} listed={runs} onList={onRuns} />
      {days.map((d) => (
        <section key={d.day} aria-label={d.day}>
          <h3 className="pb-1 font-semibold">{d.day}</h3>
          <ul>{d.lines.map((l) => <TimeLine key={l.id} line={l} typed={asked.q} project={project} sub={asked.sub} onNavigate={onNavigate} />)}</ul>
        </section>
      ))}
      {list.hasNextPage ? <Older list={list} left={total - lines.length} /> : <TheEnd hides={!admin} beginning={plain && !cell && !asked.from} />}
    </>
  );
}

const TheEnd = ({ hides, beginning }: { hides: boolean; beginning: boolean }) => <p className="text-xs text-muted-foreground">{hides && "Changes to items you do not have access to are not listed. "}{beginning && "No earlier changes."}</p>;

function QuietRuns({ n, listed, onList }: { n: number; listed: boolean; onList: (all: boolean) => void }) {
  if (listed) return <p><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => onList(false)}>Hide successful runs</Button></p>;
  if (n === 0) return null;
  return <p className="text-muted-foreground">{plural(n, "successful run")} {n === 1 ? "is" : "are"} not listed. <Button type="button" variant="link" size="text" onClick={() => onList(true)}>Show</Button></p>;
}

function Older({ list, left }: { list: ReturnType<typeof useTimelineLines>; left: number }) {
  return (
    <p>
      {list.isFetchNextPageError && <span role="alert" className="text-destructive">More changes could not be loaded. </span>}
      <Button type="button" variant="link" className="-ml-1 px-1" busy={list.isFetchingNextPage && "Loading…"} onClick={() => void list.fetchNextPage()}>{list.isFetchNextPageError ? "Try again" : `Show older changes (${sayCount(left)})`}</Button>
    </p>
  );
}

function byDay(lines: TimelineLine[]): { day: string; lines: TimelineLine[] }[] {
  const now = new Date();
  const days = new Map<string, TimelineLine[]>();
  for (const l of lines) {
    const day = dayHeading(new Date(l.at), now);
    days.set(day, [...(days.get(day) ?? []), l]);
  }
  return [...days].map(([day, of]) => ({ day, lines: of }));
}

/** Copies the whole list as text with links, for a document or a message. */
function CopyList({ project, asked, runs }: { project: string; asked: TimelineAsked; runs: boolean }) {
  const [busy, setBusy] = useState(false);
  const readNames = useReadNames();
  const copy = async () => {
    setBusy(true);
    try {
      const read = await readLines(project, asked, { limit: LINES_AT_MOST, all_runs: runs });
      const names = await readNames(read.lines.flatMap((l) => [l.actor ?? "", ...(l.said ?? []).map((p) => p.person ?? ""), ...peopleIn(l.note ?? "")]).filter(Boolean));
      await navigator.clipboard.writeText(asText(read.lines, names));
      const n = read.lines.length;
      toast({ text: read.total > n ? `The latest ${sayCount(n)} of ${sayCount(read.total)} copied. Select a shorter period to copy the rest` : `${plural(n, "line")} copied` });
    } catch (e) {
      toast({ text: `The list could not be copied: ${(e as Error).message}. Try again` });
    }
    setBusy(false);
  };
  return <Button type="button" variant="outline" title="Copies the list as text with links" busy={busy && "Copying…"} onClick={() => void copy()}><Copy aria-hidden />Copy list</Button>;
}
