import { useState } from "react";
import { useTimelineMarks, type TimelineMarks } from "@/api/portal/hooks/projectTimeline";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { errorText } from "../projectFormat";
import type { Opened } from "./chartModel";
import { TimelineChart, ZOOM } from "./TimelineChart";
import { NothingHere, TimelineLog } from "./TimelineLog";
import { TimelinePanel } from "./TimelinePanel";
import { filtered, queryOf, rangeOf, readState, stateQuery, unfiltered, wholeRange, zoomed, type Range, type TimelineState } from "./timelineState";
import { TimelineToolbar } from "./TimelineToolbar";
import { createdLine } from "./timelineWords";

type Nav = (path: string, opts?: { replace?: boolean }) => void;

// ProjectTimeline is the project's Timeline tab (#3159): what happened and
// when, drawn or as a log. The address holds the view, the range and the
// filters, so a reload and a shared link show the same thing to whoever may see
// it.
export function ProjectTimeline({ view, location, onNavigate }: { view: ProjectView; location: string; onNavigate: Nav }) {
  const state = readState(location);
  const phone = useIsMobile();
  const [now] = useState(() => Date.now());
  const query = queryOf(state, now);
  const drawing = state.view === "timeline";
  const base = `/projects/${encodeURIComponent(view.id)}/timeline`;
  const go = (s: TimelineState) => onNavigate(base + stateQuery(s), { replace: true });
  const marks = useTimelineMarks(view.id, query, drawing);
  const range = rangeOf(state, now) ?? wholeRange(Math.min(Date.parse(view.created_at), Date.parse(marks.data?.from ?? view.created_at)), now);
  return (
    <div className="space-y-3">
      <TimelineToolbar
        project={view.id}
        state={state}
        query={query}
        phone={phone}
        hasSubs={view.children.length > 0}
        onState={go}
        onZoom={(into) => go({ ...state, range: zoomed(range, into ? 1 / ZOOM : ZOOM) })}
      />
      {drawing ? (
        <Drawing
          key={JSON.stringify([state.kinds, state.person, state.sub])}
          project={view.id}
          marks={marks.data}
          error={marks.error}
          state={state}
          range={range}
          now={now}
          phone={phone}
          onState={go}
          onNavigate={onNavigate}
        />
      ) : (
        <TimelineLog project={view.id} query={query} narrowed={filtered(state)} phone={phone} onNavigate={onNavigate} onClear={() => go(unfiltered(state))} />
      )}
    </div>
  );
}

interface DrawingProps {
  project: string;
  marks?: TimelineMarks;
  error: Error | null;
  state: TimelineState;
  range: Range;
  now: number;
  phone: boolean;
  onState: (s: TimelineState) => void;
  onNavigate: Nav;
}

/** Drawing is the chart, what its marks mean, and the entries of the mark that is open. */
function Drawing({ project, marks, error, state, range, now, phone, onState, onNavigate }: DrawingProps) {
  const [opened, setOpened] = useState<Opened | null>(null);
  if (error) return <p className="text-sm text-destructive">{errorText(error, "the timeline could not be read")}</p>;
  if (!marks) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (isEmpty(marks) && narrowed(state)) return <NothingHere narrowed onClear={() => onState(unfiltered(state))} />;
  const fresh = isFresh(marks, state);
  return (
    <div className={cn("grid items-start gap-3.5", opened && !phone && "grid-cols-[minmax(0,1fr)_320px]")}>
      <div className="min-w-0 space-y-2">
        <div className="space-y-3 rounded-xl border bg-card p-3">
          <TimelineChart marks={marks} range={range} now={now} selected={opened?.key} phone={phone} onRange={(r) => onState({ ...state, range: r })} onOpen={setOpened} />
          {fresh ? <p className="text-sm">{createdLine(marks.created_at, marks.created_by)}</p> : <Legend runs={marks.days.length > 0} />}
        </div>
        <p className="text-xs text-muted-foreground">
          {keptLine(marks)}Drag to move, scroll to zoom, or use the arrow keys, Enter, + and −.
        </p>
      </div>
      {opened && <TimelinePanel key={opened.key} project={project} opened={opened} within={{ person: state.person, sub: state.sub }} onNavigate={onNavigate} onClose={() => setOpened(null)} />}
    </div>
  );
}

const isEmpty = (m: TimelineMarks) => m.lanes.length === 0 && m.days.length === 0;

/** narrowed is a chart drawn for some kinds, or for one person. */
const narrowed = (s: TimelineState) => s.kinds.length > 0 || !!s.person;

/** keptLine says how far back runs go, where the chart draws any. */
const keptLine = (m: TimelineMarks) => (m.days.length > 0 ? `Runs are kept for ${m.runs_kept_days} days. ` : "");

/** isFresh is a chart with nothing on it but the project's creation, with no filter to explain it. */
const isFresh = (m: TimelineMarks, s: TimelineState) => onlyCreated(m) && !filtered(s);

/** onlyCreated is a project nothing has happened to since it was made. */
function onlyCreated(m: TimelineMarks): boolean {
  return m.days.length === 0 && m.lanes.length === 1 && m.lanes[0]!.kind === "project" && m.lanes[0]!.marks.reduce((n, k) => n + k.count, 0) === 1;
}

function Legend({ runs }: { runs: boolean }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      <span>● one change</span>
      <span>③ several, select to open</span>
      <span>◇ rollback</span>
      {runs && (
        <>
          <span className="text-destructive">✕ failed run</span>
          <span>▮ runs each day</span>
        </>
      )}
    </div>
  );
}
