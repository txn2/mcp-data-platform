import { useMemo, useRef, type CSSProperties, type ReactNode } from "react";
import { ArrowLeft, Plus, SearchX, Waypoints } from "lucide-react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Picker } from "@/components/ui/picker";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { cn } from "@/lib/utils";
import { sayNumber } from "@/lib/values";
import { NEW_PAGE } from "../pages/address";
import { KnowledgeFrame, type KnowledgePageProps, type Navigate } from "../parts/KnowledgeFrame";
import { NOTHING, viewPath, type ViewName } from "./address";
import { GraphCanvas } from "./GraphCanvas";
import { GraphPanel, isPicked } from "./GraphPanel";
import { GraphTable } from "./GraphTable";
import { networkSource } from "./itemSource";
import { wordsOf } from "./kinds";
import { Mark } from "./Mark";
import { countKinds } from "./network";
import { useGraph, type Graph } from "./useGraph";
import { useRest } from "./useRest";

const VIEWS: { value: ViewName; label: string }[] = [{ value: "network", label: "Network" }, { value: "type", label: "By type" }, { value: "table", label: "Table" }];
const STEPS = ["1", "2", "3"].map((value) => ({ value, label: value === "1" ? "Direct links" : `${value} steps` }));

// From one edge of the page to the other, whatever the page leaves free there.
const EDGES = "-mx-3 sm:-mx-6";
const BAR = `${EDGES} grid gap-1.5 border-b px-3 pb-2.5 sm:px-6`;
const TOOLS = "flex flex-wrap items-center gap-2 md:gap-3";
const FIND = "min-w-40 max-w-70 max-md:max-w-none";

/** The types, each of which can be hidden. */
function Types({ graph: { net, view, act } }: { graph: Graph }) {
  const kinds = useMemo(() => countKinds(net.items), [net]);
  return (
    <div role="group" aria-label="Types shown" className="-mx-1.5 flex max-md:overflow-x-auto md:flex-wrap">
      {kinds.map(({ kind, count }) => {
        const off = view.off.includes(kind);
        const { many } = wordsOf(kind);
        return (
          <Button key={kind} type="button" variant="ghost" aria-pressed={!off} title={`${off ? "Show" : "Hide"} ${many.toLowerCase()}`} className={cn("px-1.5 font-normal", off && "text-muted-foreground line-through")} onClick={() => act.toggle(kind)}>
            <Mark kind={kind} />{many}<span className="text-xs text-muted-foreground">{sayNumber(count)}</span>
          </Button>
        );
      })}
    </div>
  );
}

function Bar({ graph }: { graph: Graph }) {
  const { net, view, act } = graph;
  const source = useMemo(() => ({ ...networkSource(net), placeholder: "Search items" }), [net]);
  const show = (next: ViewName) => act.go({ view: next, ...(next !== "network" && { around: "", steps: 1 }) });
  return (
    <div className={BAR}>
      <div className={TOOLS}>
        <SegmentedControl label="View" value={view.view} onChange={show} options={VIEWS} />
        <Picker label="Search items" className={FIND} source={source} value={[]} onChange={([ref]) => { if (ref) act.pick(net.at.get(ref)!); }} />
        <Button type="button" variant="outline" onClick={() => act.connect("", "")}>Find a connection</Button>
      </div>
      <Types graph={graph} />
    </div>
  );
}

/** Over the drawing of one item: how far from it, and the way back. */
function Around({ graph: { view, act } }: { graph: Graph }) {
  return (
    <div className="absolute top-3 left-3.5 flex flex-wrap gap-2.5">
      <Button type="button" variant="outline" onClick={() => act.go({ around: "", steps: 1 })}><ArrowLeft aria-hidden />Full graph</Button>
      <SegmentedControl label="Links shown" value={String(view.steps)} onChange={(steps) => act.go({ steps: Number(steps) }, true)} options={STEPS} />
    </div>
  );
}

function Stage({ graph }: { graph: Graph }) {
  const { net, view, center, act } = graph;
  if (net.items.every((i) => view.off.includes(i.kind))) return <Say className="px-6" icon={Waypoints} title="All types are hidden" actions={<Button type="button" onClick={() => act.go({ off: [] }, true)}>Show all types</Button>}>Select a type above to show its items.</Say>;
  if (view.view === "table") return <GraphTable graph={graph} />;
  return <GraphCanvas graph={graph}>{center >= 0 && <Around graph={graph} />}</GraphCanvas>;
}

/** On a phone, how much of what is under the drawing can be seen before it is scrolled. */
const PEEK = 56;
const SPLIT = `${EDGES} -mt-4 -mb-3 grid grid-cols-[minmax(0,1fr)] sm:-mb-6 lg:h-(--rest) lg:grid-cols-[minmax(0,1fr)_20.5rem]`;

/** The drawing with its details beside it, or on a narrow screen under it, in the rest of the page. */
function Split({ stage, details, picked }: { stage: ReactNode; details: ReactNode; picked: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const style = { "--rest": `${useRest(box)}px`, "--peek": `${PEEK}px` } as CSSProperties;
  return (
    <div ref={box} style={style} className={cn(SPLIT, picked ? "max-lg:h-(--rest) max-lg:grid-rows-[minmax(0,1fr)_auto]" : "max-lg:grid-rows-[calc(var(--rest)-var(--peek))_auto]")}>
      <div className="relative min-h-0 overflow-hidden">{stage}</div>
      <aside aria-label="Details" className={cn("border-t bg-card p-4 lg:overflow-y-auto lg:border-t-0 lg:border-l", picked && "max-lg:max-h-[calc(var(--rest)*0.46)] max-lg:overflow-y-auto")}>{details}</aside>
    </div>
  );
}

const LINES = ["w-52", "w-32", "w-44", "w-36", "w-40", "w-28"];

/** The shape of the page while the network is loaded. */
function Shape() {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div className={BAR}>
        <div className={TOOLS}><Skeleton className="h-control w-50" /><Skeleton className={cn("h-field flex-1", FIND)} /><Skeleton className="h-control w-34" /></div>
        <div className="flex h-control items-center gap-5 overflow-hidden">{["w-36", "w-20", "w-24", "w-28", "w-20"].map((w, i) => <Skeleton key={i} className={cn("h-2.5 shrink-0", w)} />)}</div>
      </div>
      <Split picked={false} stage={null} details={<div className="grid gap-5"><Skeleton className="h-3.5 w-40" />{LINES.map((w) => <Skeleton key={w} className={cn("h-2.5", w)} />)}</div>} />
    </div>
  );
}

/** Why there is nothing to draw. */
function Instead({ state, onNavigate }: { state: ReturnType<typeof useGraph>; onNavigate: Navigate }): ReactNode {
  const writes = usePortalAccess().knowledge === "write";
  if (state.failed) return <NotLoaded what="The graph" onRetry={state.again} />;
  if (state.gone) return <Say icon={SearchX} title="This item is not in the graph" actions={<Button type="button" onClick={() => onNavigate(viewPath({ ...state.view, ...NOTHING }))}>Show full graph</Button>}>It has been deleted or you do not have access to it.</Say>;
  if (!state.empty) return <Loading label="Loading the graph" onRestart={state.again}><Shape /></Loading>;
  return (
    <Say icon={Waypoints} title="No links yet" actions={writes && <Button type="button" onClick={() => onNavigate(NEW_PAGE)}><Plus aria-hidden />New page</Button>}>
      The graph shows your pages, tables, assets and automations, and the links between them. Mention a table or an asset on a page, and both appear here.
    </Say>
  );
}

/** How the items of Knowledge are linked, all in one drawing (#3335, #3618). */
export function GraphPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const { graph, ...state } = useGraph({ currentPath, onNavigate });
  const drawn = graph && !state.gone && !state.empty;
  return (
    <KnowledgeFrame tab="graph" onNavigate={onNavigate}>
      {drawn ? <><Bar graph={graph} /><Split picked={isPicked(graph)} stage={<Stage graph={graph} />} details={<GraphPanel graph={graph} onNavigate={onNavigate} />} /></> : <Instead state={state} onNavigate={onNavigate} />}
    </KnowledgeFrame>
  );
}
