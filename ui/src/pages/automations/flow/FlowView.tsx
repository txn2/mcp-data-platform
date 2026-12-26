import { useRef, useState, type ReactNode } from "react";
import { Maximize2, ZoomIn, ZoomOut } from "lucide-react";

import { ExpandedView } from "@/components/ui/expanded-view";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { toLine } from "../routes";
import { titleOf } from "../words";
import { Drawing } from "./Drawing";
import { OtherCalls, RunNote } from "./FlowNotes";
import { isPlaced } from "./runOnSteps";
import type { Shown } from "./shown";
import { StepDetail, type Detailed } from "./StepDetail";
import { StepList } from "./StepList";
import { DOES, LEGEND } from "./stepWords";
import { TimeView } from "./TimeView";
import { shownOf, useSteps, type Steps, type Told } from "./useSteps";

type View = "steps" | "drawing" | "time";

/** With less than this beside the steps, what is known about one stands under it. */
const ROOM = 900;
const [SMALLEST, LARGEST, STEP] = [0.5, 1.6, 0.1];
/** The server draws no more than this. */
const PARTS_MOST = 600;

const Legend = () => <p className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">{LEGEND.map(([does, text]) => <span key={does} className="inline-flex items-center gap-1.5"><span aria-hidden className={cn("size-2.5 rounded-xs", DOES[does].fill)} />{text}</span>)}</p>;

function Views({ now, timed, onShow }: { now: View; timed: boolean; onShow: (v: View) => void }) {
  const phone = useIsMobile();
  const options: [View, string][] = [["steps", "Steps"], ...(phone ? [] : [["drawing", "Drawing"] as [View, string]]), ...(timed ? [["time", "Time"] as [View, string]] : [])];
  if (options.length < 2) return null;
  return <SegmentedControl label="How to show the steps" value={now} onChange={onShow} options={options.map(([value, text]) => ({ value, text, label: text }))} />;
}

function Zoom({ zoom, onZoom }: { zoom: number; onZoom: (z: number) => void }) {
  const by = (d: number) => () => onZoom(Math.round((zoom + d) * 10) / 10);
  return (
    <span className="flex items-center gap-1">
      <IconButton label="Smaller" disabled={zoom <= SMALLEST} onClick={by(-STEP)}><ZoomOut aria-hidden /></IconButton>
      <span className="w-10 text-center text-muted-foreground tabular-nums">{Math.round(zoom * 100)}%</span>
      <IconButton label="Larger" disabled={zoom >= LARGEST} onClick={by(STEP)}><ZoomIn aria-hidden /></IconButton>
    </span>
  );
}

function Body({ view, zoom, told, at, shown }: { view: View; zoom: number; told: Told; at: Steps; shown: Shown }) {
  const { run, one } = told;
  if (view === "time" && run) return <TimeView steps={at.steps} run={run} shown={shown} />;
  if (view === "steps") return <StepList items={at.tree} shown={shown} />;
  const open = run && isPlaced(run) && run.status !== "succeeded" ? shown.notReached : undefined;
  return (
    <>
      <Legend />
      {shown.detail}
      <Drawing items={at.tree} shown={shown} start={one.row.form ? "The form is sent" : "Start"} end={open} zoom={zoom} />
    </>
  );
}

/** The view a person asked for, or the steps where it has nothing to show. */
function useView({ run }: Told) {
  const phone = useIsMobile();
  const [asked, setAsked] = useState<View>("drawing");
  const timed = run !== undefined && isPlaced(run) && run.timeline.length > 0;
  const none = asked === "time" ? !timed : asked === "drawing" && phone;
  return { view: none ? "steps" as const : asked, timed, setAsked };
}

/** What the steps stand under: which view, which run, how large. */
function Tools({ of: { view, timed, setAsked }, zoom, onZoom, full, children }: { of: ReturnType<typeof useView>; zoom: number; onZoom: (z: number) => void; full: ReturnType<typeof useExpandedView>; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Views now={view} timed={timed} onShow={setAsked} />
      {children}
      <span className="flex-1" />
      {view === "drawing" && <Zoom zoom={zoom} onZoom={onZoom} />}
      {!full.expanded && <Button type="button" variant="ghost" onClick={full.expand}><Maximize2 aria-hidden />Full screen</Button>}
    </div>
  );
}

/** What has to be known before the steps are read. */
function Before({ told, at, view, onLine }: { told: Told; at: Steps; view: View; onLine: (line: number) => void }) {
  const { one, run, graph, version } = told;
  return (
    <>
      {run && <RunNote run={run} one={one} numbers={at.numbers} onChoose={at.choose} onLine={onLine} />}
      {(graph.truncated || graph.structure?.truncated) && <Note title={`Only the first ${sayCount(PARTS_MOST)} parts are shown.`}>The automation has more. Read the rest in Source.</Note>}
      {view !== "time" && <p className="text-muted-foreground">{plural(at.steps.length, "step")} in version {sayCount(version)}. Press a step to read more.</p>}
      {run && <OtherCalls run={run} />}
    </>
  );
}

/** The steps, and beside them what is known about the chosen one. */
export function FlowView({ told, tools }: { told: Told; tools: ReactNode }) {
  const { one, graph, version, run } = told;
  const box = useRef<HTMLDivElement>(null);
  const beside = useElementWidth(box) >= ROOM;
  const [zoom, setZoom] = useState(1);
  const full = useExpandedView();
  const at = useSteps(told);
  const shows = useView(told);
  const onLine = (line: number) => one.go(toLine(one, line, version));
  const of: Detailed = { one, version, graph, names: told.names, run, at: told.at, numbers: at.numbers, onChoose: at.choose, onLine };
  const detail = at.open && <StepDetail step={at.open.step} of={of} focus={!beside} onClose={at.close} />;
  const shown = shownOf(told, at, onLine, beside ? undefined : detail);
  const side = beside && detail;
  return (
    <ExpandedView expanded={full.expanded} title={`Steps of ${titleOf(one.row)}`} onClose={full.close}>
      <div ref={box} className={cn("grid grid-cols-[minmax(0,1fr)] items-start gap-3", side && "grid-cols-[minmax(0,1fr)_20rem]")}>
        <section aria-label={`Steps of version ${version}`} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border bg-card p-3">
          <Tools of={shows} zoom={zoom} onZoom={setZoom} full={full}>{tools}</Tools>
          <Before told={told} at={at} view={shows.view} onLine={onLine} />
          <Body view={shows.view} zoom={zoom} told={told} at={at} shown={shown} />
        </section>
        {side && <div className="sticky top-3 max-h-[calc(100dvh-2rem)] overflow-y-auto">{detail}</div>}
      </div>
    </ExpandedView>
  );
}
