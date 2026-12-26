import type { ReactNode } from "react";
import { Check, ChevronDown, ChevronRight, CornerDownLeft, OctagonX, Play, Repeat, Split, type LucideIcon } from "lucide-react";

import type { ListedAutomation } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { Line, Stage, StepLine } from "./lines";
import { MarkText } from "./MarkText";
import { sayNext, sayStarts } from "./startWords";
import type { Thing } from "./things";
import type { Flow } from "./told";

// The steps from top to bottom, with what each reads at its left and what it
// writes or sends at its right. In a narrow place both stand under the step.
// Either way it is one list, in the order in which the steps are done.

interface Look {
  flow: Flow;
  wide: boolean;
}

const MOST = 4;
const LANES = "mx-auto grid w-full max-w-270 grid-cols-[minmax(9.5rem,1fr)_minmax(18.75rem,26.25rem)_minmax(9.5rem,1fr)]";

const ThingCard = ({ thing: { icon: Icon, name, note } }: { thing: Thing }) => (
  <li className="flex max-w-full min-w-0 items-center gap-2 rounded-sm border bg-card px-2.25 py-1.25 text-left">
    <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
    <span className="min-w-0"><span title={name} className="block truncate">{name}</span><span title={note} className="block truncate text-xs text-muted-foreground">{note}</span></span>
  </li>
);

/** One arrow for all of the things: into the step, or out of it. */
const Arrow = () => (
  <span aria-hidden className="relative h-px w-10 shrink-0 bg-input">
    <span className="absolute -top-[3px] right-0 size-1.75 rotate-45 border-t border-r border-input" />
  </span>
);

/** How each side is laid out in a wide place: what is read ends at the step, what is written starts there. */
const SIDES = {
  in: { word: "Reads", at: "col-start-1 justify-end", list: "justify-items-end", several: "border-r border-input pr-2" },
  out: { word: "Writes", at: "col-start-3", list: "justify-items-start", several: "border-l border-input pl-2" },
};

function Things({ things, word, className }: { things: Thing[]; word: string; className?: string }) {
  const shown = things.length > MOST ? things.slice(0, MOST - 1) : things;
  return (
    <ul aria-label={word} className={cn("grid min-w-0 gap-1.5", className)}>
      {shown.map((t) => <ThingCard key={t.note + t.name} thing={t} />)}
      {shown.length < things.length && <li className="text-xs text-muted-foreground">and {sayCount(things.length - shown.length)} more</li>}
    </ul>
  );
}

function Side({ things, side, wide }: { things: Thing[]; side: "in" | "out"; wide: boolean }) {
  const { word, at, list, several } = SIDES[side];
  if (things.length === 0) return wide ? <span aria-hidden className={cn("row-start-1", at)} /> : null;
  if (!wide) return <div className="grid grid-cols-[3rem_minmax(0,1fr)] items-baseline gap-2 pt-1.5 pl-7"><span aria-hidden className="text-xs text-muted-foreground">{word}</span><Things things={things} word={word} /></div>;
  return (
    <div className={cn("row-start-1 flex min-w-0 items-center py-1.5", at)}>
      {side === "out" && <Arrow />}
      <Things things={things} word={word} className={cn(list, things.length > 1 && several)} />
      {side === "in" && <Arrow />}
    </div>
  );
}

/** One row of the drawing: a card in the middle, on the line that joins them all. */
function Row({ wide, first, last, things, children }: { wide: boolean; first?: boolean; last?: boolean; things?: { reads: Thing[]; writes: Thing[] }; children: ReactNode }) {
  return (
    <li className={wide ? "col-span-3 grid grid-cols-subgrid" : "grid grid-cols-[minmax(0,1fr)] pt-3 first:pt-0"}>
      <div className={cn("relative grid min-w-0 content-center", wide && "col-start-2 row-start-1 py-1.5")}>
        {wide && <span aria-hidden className={cn("absolute left-1/2 w-px bg-input", first ? "top-1/2" : "top-0", last ? "bottom-1/2" : "bottom-0")} />}
        {children}
      </div>
      {things && <><Side things={things.reads} side="in" wide={wide} /><Side things={things.writes} side="out" wide={wide} /></>}
    </li>
  );
}

const CARD = "relative flex w-full items-start gap-2.5 rounded-md border px-3 py-2.25 text-left";
/** A card that is a button: it is as high as its text, which wraps. */
const PRESSED = `${CARD} h-auto max-md:min-h-11 shrink justify-start font-normal whitespace-normal`;

const Small = ({ icon: Icon, children }: { icon: LucideIcon; children: ReactNode }) => <span className="flex items-start gap-1.25 text-xs text-muted-foreground"><Icon aria-hidden className="mt-0.5 size-3.25 shrink-0" /><span className="min-w-0 wrap-anywhere">{children}</span></span>;

const Notes = ({ when, loops }: { when: string[]; loops: string[] }) => (
  <>
    {when.map((t, i) => <Small key={i} icon={Split}>{t}</Small>)}
    {loops.map((t, i) => <Small key={i} icon={Repeat}>{t}</Small>)}
  </>
);

function StepCard({ line, flow }: { line: StepLine; flow: Flow }) {
  const mark = flow.markOf(line.id);
  const on = flow.selected?.id === line.id;
  return (
    <Button type="button" variant="outline" id={`step-${line.id}`} aria-pressed={on} onClick={() => flow.select(on ? undefined : line.id)} className={cn(PRESSED, mark?.state === "bad" && "border-destructive", mark?.state === "off" && "border-dashed bg-background", on && "border-primary ring-1 ring-primary")}>
      <span className="min-w-4 font-medium text-muted-foreground tabular-nums">{sayCount(line.item.no)}</span>
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className={cn("font-medium wrap-anywhere", mark?.state === "off" && "text-muted-foreground")}>{line.says}</span>
        <Notes {...line} />
        <MarkText mark={mark} />
      </span>
    </Button>
  );
}

function StageCard({ stage, flow }: { stage: Stage; flow: Flow }) {
  const open = flow.isOpen(stage.id);
  const Fold = open ? ChevronDown : ChevronRight;
  return (
    <Button type="button" variant="outline" aria-expanded={open} onClick={() => flow.fold(stage.id)} className={PRESSED}>
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="font-medium wrap-anywhere">{stage.says}</span>
        <span className="text-xs text-muted-foreground">Steps {sayCount(stage.first)} to {sayCount(stage.last)}</span>
        <Notes {...stage} />
      </span>
      <Fold aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
    </Button>
  );
}

const Choice = ({ says }: { says: string }) => <span className="relative mx-auto flex max-w-full items-center gap-1.5 rounded-full bg-muted px-3 py-1.25 font-medium"><Split aria-hidden className="size-4 shrink-0" /><span className="min-w-0 wrap-anywhere">{says}</span></span>;

function EndCard({ line: { kind, says, when, loops } }: { line: Extract<Line, { kind: "stop" | "return" }> }) {
  const Icon = kind === "stop" ? OctagonX : CornerDownLeft;
  return <div className={cn(CARD, "bg-background py-1.5 text-muted-foreground")}><Icon aria-hidden className="mt-0.5 size-4 shrink-0" /><span className="grid min-w-0 flex-1 gap-0.5"><span className="wrap-anywhere">{says}</span><Notes when={when} loops={loops} /></span></div>;
}

function LineRow({ line, flow, wide }: { line: Line } & Look) {
  switch (line.kind) {
    case "step": return <Row wide={wide} things={line}><StepCard line={line} flow={flow} /></Row>;
    case "choice":
    case "start": return <Row wide={wide}>{line.kind === "start" ? <h3 className="relative mx-auto max-w-full rounded-full bg-muted px-3 py-1.25 font-medium wrap-anywhere">{line.says}</h3> : <Choice says={line.says} />}</Row>;
    case "stage": {
      const open = flow.isOpen(line.id);
      return (
        <>
          <Row wide={wide} things={open ? undefined : line}><StageCard stage={line} flow={flow} /></Row>
          {open && line.lines.map((l) => <LineRow key={l.id} line={l} flow={flow} wide={wide} />)}
        </>
      );
    }
    default: return <Row wide={wide}><EndCard line={line} /></Row>;
  }
}

const Filled = ({ icon: Icon, children }: { icon: LucideIcon; children: ReactNode }) => <div className={cn(CARD, "border-transparent bg-muted")}><Icon aria-hidden className="mt-0.5 size-4 shrink-0" /><div className="grid min-w-0 flex-1 gap-0.5">{children}</div></div>;

function Heads() {
  const head = "pb-2 text-xs text-muted-foreground";
  return <div aria-hidden className={LANES}><span className={cn(head, "pr-10 text-right")}>Reads</span><span className={cn(head, "text-center")}>Steps</span><span className={cn(head, "pl-10")}>Writes and sends</span></div>;
}

const WAITING = ["w-3/5", "w-2/5", "w-1/2", "w-3/5", "w-2/5"];

/** The start, the steps and the end. Without a flow, the shape of steps that are still read. */
export function Lanes({ row, flow, wide }: { row?: ListedAutomation; flow?: Flow; wide: boolean }) {
  const next = row && sayNext(row);
  return (
    <div>
      {wide && <Heads />}
      <ol aria-label="Steps" aria-busy={!flow} className={wide ? LANES : "grid grid-cols-[minmax(0,1fr)]"}>
        <Row wide={wide} first>
          <Filled icon={Play}>{row ? <span className="font-medium wrap-anywhere">Starts: {sayStarts(row)}</span> : <Skeleton className="my-1 h-3 w-2/5" />}{next && <span className="text-xs text-muted-foreground">{next}</span>}</Filled>
        </Row>
        {flow ? flow.lines.map((l) => <LineRow key={l.id} line={l} flow={flow} wide={wide} />) : WAITING.map((w, i) => <Row key={i} wide={wide} last={i === WAITING.length - 1}><div className={cn(CARD, "items-center bg-card")}><Skeleton className="size-4" /><Skeleton className={cn("my-1 h-3", w)} /></div></Row>)}
        {flow && <Row wide={wide} last><Filled icon={Check}><span className="font-medium">Done</span></Filled></Row>}
      </ol>
    </div>
  );
}
