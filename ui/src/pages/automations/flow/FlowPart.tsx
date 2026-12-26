import { useRef, useState, type ReactNode } from "react";
import { TriangleAlert, Workflow } from "lucide-react";

import { useRunFlow, useVersionFlow, type FlowGraph, type RunFlow } from "@/api/automations/flow";
import { useHandlersOf } from "@/api/automations/of";
import { useRun } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { ShowAs } from "@/components/ui/document-parts";
import { Note, NotLoaded, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { ItemLink } from "@/components/ui/values";
import { useElementWidth } from "@/hooks/useElementWidth";
import { markdownToPlainText } from "@/lib/markdownText";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { hasDraft } from "../code/draft";
import type { One } from "../page/useOne";
import { useParams } from "../parts/useParams";
import { linkTo, toLine, toRun, toVersion } from "../routes";
import { isGuard, LastFailed, LIKE_LINK, OtherCalls, RunNotes, sayRunOf, Waiting } from "./FlowNotes";
import { AboutAutomation, StepFacts, StepSide } from "./FlowSide";
import { FunctionsToLoad } from "./FunctionsToLoad";
import { Lanes } from "./Lanes";
import { isPlaced } from "./runOnSteps";
import { mistakeOf } from "./stepWords";
import { TimeView } from "./TimeView";
import { useFlow, type Flow, type Told } from "./told";

/** From this width on, details stand beside the steps. */
const BESIDE = 1000;
/** From this width on, what is read and written stands beside each step. */
const THREE_LANES = 660;

interface FrameProps {
  one: One;
  notes?: ReactNode;
  /** Of the steps: which are open, and which is selected. */
  flow?: Flow;
  told?: Told;
  children: (wide: boolean) => ReactNode;
}

/** What the automation is for, and the button that opens or closes the groups of steps. */
function Intro({ text, flow, wide }: { text: string; flow?: Flow; wide: boolean }) {
  const all = flow?.stages.every((s) => flow.isOpen(s.id));
  const fold = flow && flow.stages.length > 0 && <Button type="button" variant="outline" onClick={() => flow.foldAll(!all)}>{all ? "Hide all steps" : "Show all steps"}</Button>;
  if (!text && !fold) return null;
  return (
    <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
      <p className={cn("max-w-[80ch] min-w-0 flex-1", wide ? "line-clamp-3" : "line-clamp-4 basis-full")}>{text}</p>
      {wide ? <span className="ml-auto min-h-control min-w-34 text-right">{fold}</span> : fold}
    </div>
  );
}

/** The details of the selected step, else of the automation. In a narrow place only a selected step has a panel, over the page. */
function Details({ one, flow, told, beside }: Pick<FrameProps, "one" | "flow" | "told"> & { beside: boolean }) {
  const line = told && flow?.selected;
  const step = told && flow && line ? { told, flow, line } : undefined;
  if (beside) return <aside aria-label="Details" className="sticky top-3 max-h-[calc(100dvh-2rem)] overflow-y-auto rounded-lg border bg-card px-4 pt-3.5 pb-5">{step ? <StepSide {...step} /> : <AboutAutomation one={one} hint={Boolean(flow)} />}</aside>;
  if (!step) return null;
  return <Sheet open kind="side" startAt="title" title={`Step ${sayCount(step.line.item.no)}`} onClose={() => step.flow.select(undefined)}><StepFacts told={step.told} line={step.line} /></Sheet>;
}

/** The steps, and beside them what is known about the automation or the selected step. */
function Frame({ one, notes, flow, told, children }: FrameProps) {
  const box = useRef<HTMLDivElement>(null);
  const width = useElementWidth(box, BESIDE);
  const beside = width >= BESIDE;
  const wide = width >= THREE_LANES;
  return (
    <div ref={box} className={cn("grid items-start gap-5", beside ? "grid-cols-[minmax(0,1fr)_19rem]" : "grid-cols-[minmax(0,1fr)]")}>
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
        {notes}
        <Intro text={markdownToPlainText(one.row.description)} flow={flow} wide={wide} />
        {children(wide)}
      </div>
      <Details one={one} flow={flow} told={told} beside={beside} />
    </div>
  );
}

/** The code cannot be read, so its steps cannot be shown. */
function Unreadable({ one, graph, version }: { one: One; graph: FlowGraph; version: number }) {
  const mistake = mistakeOf(graph);
  const line = mistake?.line;
  const { go, id, base } = one;
  return (
    <Say
      error
      icon={TriangleAlert}
      title={`The steps of version ${sayCount(version)} cannot be shown`}
      actions={
        <>
          {line && <Button type="button" onClick={() => go(toLine(one, line, version))}>Show the mistake</Button>}
          {version > 1 && <Button type="button" variant="outline" onClick={() => go(toVersion(id, version - 1, base))}>Open version {sayCount(version - 1)}</Button>}
        </>
      }
    >
      Its code has a mistake{line ? ` on line ${sayCount(line)}` : ""}{mistake && <>: {mistake.message} {mistake.hint}</>}{!mistake && "."} The automation cannot run until this is corrected.
    </Say>
  );
}

const Empty = () => <Say icon={Workflow} title="This automation has no steps to show">It does not read or write anything. It works with the values it is given and returns the result.</Say>;

const Cut = ({ graph }: { graph: FlowGraph }) => ((graph.truncated || graph.structure?.truncated) ? <Note title="Only the first part is shown">This automation is too long to show all of its steps. The rest is in its code.</Note> : null);

interface StepsProps {
  one: One;
  /** Not there while the steps are read. */
  told?: Told;
  failed: boolean;
  onRetry: () => void;
  notes: (flow?: Flow) => ReactNode;
  tools?: ReactNode;
}

const NOTHING = { graph: { ok: true, nodes: [], edges: [] }, names: undefined };

/** The steps of a version, with the results of a run on them. The notes, the start and the panel are there before the steps are. */
function Steps({ one, told, failed, onRetry, notes, tools }: StepsProps) {
  const at = useFlow(told ?? NOTHING);
  const flow = told && at;
  const [view, setView] = useState<"steps" | "time">("steps");
  const run = told?.chosen ? told.run : undefined;
  const timed = run && run.timeline.length > 0;
  const body = (wide: boolean) => {
    if (!told && failed) return <NotLoaded what="The steps" still="The automation is not affected." onRetry={onRetry} />;
    if (told && !told.graph.ok) return <Unreadable one={one} graph={told.graph} version={told.version} />;
    if (flow?.steps.length === 0) return <Empty />;
    if (flow && timed && view === "time") return <TimeView run={run} flow={flow} />;
    return <Lanes row={one.row} flow={flow} wide={wide} />;
  };
  return (
    <Frame
      one={one}
      told={told}
      flow={flow}
      notes={
        <>
          {tools && <div className="flex min-h-control flex-wrap items-center gap-x-4 gap-y-2">{tools}{timed && <ShowAs label="Show the run as" value={view} onChange={setView} options={[{ value: "steps", label: "Steps" }, { value: "time", label: "Time" }]} className="ml-auto" />}</div>}
          {notes(flow)}
          {told && <Cut graph={told.graph} />}
          {run && <OtherCalls run={run} />}
        </>
      }
    >
      {body}
    </Frame>
  );
}

/** What the last run did, where it ran the version that is shown. */
const fits = (run: RunFlow | undefined, version: number) => (run && run.version === version && isPlaced(run) ? run : undefined);

/** What the notices and the marks on the steps need. They come together, so that nothing moves when one arrives. */
function useLast(one: One) {
  const { id, row, can } = one;
  const guards = can && isGuard(one);
  const run = can ? row.last_run?.id : undefined;
  const last = useRunFlow(id, run);
  const handlers = useHandlersOf(id, guards);
  return { last: last.data, waits: Boolean(run && last.isPending) || (guards && handlers.isPending) };
}

/** The steps of the version that runs now, and the results of the last run. */
function Now({ one }: { one: One }) {
  const { id, can, full: { source, contract: { version } } } = one;
  const steps = useVersionFlow(id, version);
  const { last, waits } = useLast(one);
  const other = last && last.version !== version ? last.version : undefined;
  const notes = (flow?: Flow) => (
    <>
      <LastFailed one={one} flow={flow} version={other} />
      <Waiting one={one} />
      {can && hasDraft(id, source) && <Note title="You have changes that are not saved">The steps are those of version {sayCount(version)}. They change when you save.</Note>}
    </>
  );
  const told = steps.data && !waits ? { one, graph: steps.data, names: steps.data.step_names, version, run: fits(last, version) } : undefined;
  return <Steps one={one} told={told} failed={steps.isError} onRetry={() => void steps.refetch()} notes={notes} />;
}

/** The steps of the version that one run used, and what the run did at each. */
function OfRun({ one, run, onLast }: { one: One; run: string; onLast: () => void }) {
  const asked = useRunFlow(one.id, run);
  const { data } = useRun(one.id, run);
  const to = toRun(one.id, run, one.base);
  const tools = (
    <>
      <b className="font-semibold">{sayRunOf(data?.started_at ?? data?.created_at)}</b>
      <ItemLink name="Open the run" href={linkTo(to)} onOpen={() => one.go(to)} />
      <Button type="button" variant="link" className={LIKE_LINK} onClick={onLast}>Show the last run</Button>
    </>
  );
  const flow = asked.data;
  const told = flow && { one, graph: flow.graph, names: flow.step_names, version: flow.version, run: isPlaced(flow) ? flow : undefined, chosen: true };
  return <Steps one={one} told={told} failed={asked.isError} onRetry={() => void asked.refetch()} notes={(at) => flow && <RunNotes one={one} run={flow} flow={at} />} tools={tools} />;
}

/** What a library offers in place of steps. */
export function LibraryFunctions({ one }: { one: One }) {
  const { version } = one.full.contract;
  const asked = useVersionFlow(one.id, version);
  if (asked.isError) return <NotLoaded what="The functions" still="The library is not affected." onRetry={() => void asked.refetch()} />;
  if (!asked.data) return null;
  if (!asked.data.ok || !asked.data.library) return <Unreadable one={one} graph={asked.data} version={version} />;
  return <FunctionsToLoad library={asked.data.library} onLine={(line) => one.go(toLine(one, line, version))} />;
}

/** What an automation does, step by step (#3408, #3630). */
export function FlowPart({ one }: { one: One }) {
  const { get, set } = useParams(one.currentPath, one.go);
  const run = one.can ? get("run") : null;
  // "new" opens the window that runs it, over the steps.
  return run && run !== "new" ? <OfRun key={run} one={one} run={run} onLast={() => set({ run: null })} /> : <Now one={one} />;
}
