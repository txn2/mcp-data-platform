import * as React from "react";
import { Check, ChevronRight, Info } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { counted, isLive, jobWord, sayStep, sayTook, sayUsual, shareDone, type JobState, type JobStep } from "@/lib/job";
import { jobOnScreen } from "@/lib/jobFollow";
import { plural, sayDuration } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { useCopyText } from "./document-parts";
import { Note } from "./say";
import { Status } from "./status";

/** How far something is. With no share it shows that work goes on, and makes up no number. */
export function ProgressBar({ share, label, className }: { share: number | null; label: string; className?: string }) {
  if (share === null) {
    return (
      <div role="progressbar" aria-label={label} className={cn("relative h-1.5 w-full overflow-hidden rounded-full bg-muted bg-[repeating-linear-gradient(115deg,var(--color-border)_0_6px,transparent_6px_13px)]", className)}>
        <i aria-hidden className="absolute inset-y-0 w-[30%] animate-[download-indeterminate_1.6s_linear_infinite] rounded-full bg-primary motion-reduce:left-[8%] motion-reduce:animate-none" />
      </div>
    );
  }
  return (
    <div role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share)} className={cn("h-1.5 w-full overflow-hidden rounded-full bg-muted", className)}>
      <i aria-hidden className="block h-full rounded-full bg-primary" style={{ width: `${share}%` }} />
    </div>
  );
}

/** Milliseconds since a moment, counted while it runs. */
function useElapsed(since: string | Date | undefined, runs: boolean): number {
  const [now, setNow] = React.useState(() => Date.now());
  React.useEffect(() => {
    if (!runs) return;
    const tick = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(tick);
  }, [runs]);
  return since ? Math.max(0, now - new Date(since).getTime()) : 0;
}

/** What stopping does, said before it is done. */
export interface StopQuestion {
  /** "Stop releasing?" */
  title: string;
  /** What is kept and what is undone. */
  text: React.ReactNode;
  /** "Stop releasing" */
  act: string;
  /** A refusal is shown, and the work goes on. */
  run: () => void | Promise<void>;
}

type Halt = "" | "asking" | "stopping" | "refused";

/** Asks first, waits for the work to end, and says when it could not be stopped. */
function useStop(stop: StopQuestion | undefined, live: boolean) {
  const [halt, setHalt] = React.useState<Halt>("");
  const go = async () => {
    setHalt("stopping");
    try {
      await stop?.run();
    } catch {
      setHalt("refused");
    }
  };
  const question = stop && (
    <ConfirmDialog
      // Work that ends takes the question about it along.
      open={halt === "asking" && live}
      onOpenChange={(open) => setHalt(open ? "asking" : "")}
      title={stop.title}
      description={stop.text}
      confirmLabel={stop.act}
      cancelLabel="Let it go on"
      destructive
      onConfirm={() => void go()}
    />
  );
  return { halt: live ? halt : ("" as Halt), ask: () => setHalt("asking"), question };
}

export interface JobProblem {
  what: string;
  why: React.ReactNode;
}

export interface JobResult {
  /** "Version 15 is on staging", "It failed at “Drawing the pages”" */
  title: string;
  /** Why, in plain words. */
  text?: React.ReactNode;
  /** What was left out of something that is done. */
  problems?: JobProblem[];
  /** The fix, for whoever can make it. */
  todo?: React.ReactNode;
  /** What is still true. */
  still?: React.ReactNode;
  /** What it wrote while it worked. */
  log?: string;
}

export interface JobPanelProps {
  /** Its id. While this is on the screen, its end is not also said at the bottom (lib/jobFollow). */
  id?: string;
  state: JobState;
  /** What it does: "Releasing version 15 to staging". */
  name: string;
  steps?: JobStep[];
  /** The step it is at, counted from 0. */
  at?: number;
  /** How many of the step's parts are done. */
  done?: number;
  /** What it is on now, when it has no steps. */
  now?: string;
  startedAt?: string | Date;
  tookMs?: number;
  /** "Usually 2 to 3 minutes." Left out when nobody knows. */
  usual?: string;
  /** The longest that is usual, in seconds. */
  usualMost?: number;
  /** How many go first. */
  ahead?: number;
  /** Whether the page may be left, and where the result will be. */
  leave?: React.ReactNode;
  /** This page no longer hears from it, though it goes on. */
  lost?: boolean;
  stop?: StopQuestion;
  /** Why it can no longer be stopped. */
  noStop?: string;
  result?: JobResult;
  /** What to do with the result, most useful first. */
  actions?: React.ReactNode;
  onAgain?: () => void;
  onClose?: () => void;
  className?: string;
}

const LINE = "flex flex-wrap items-baseline gap-x-2";

type Place = "past" | "now" | "next";

const PLACES: Record<Place, { said: string; row: string; mark: string }> = {
  past: { said: ", done", row: "", mark: "border-ok text-ok" },
  now: { said: ", now", row: "font-semibold", mark: "border-primary bg-primary" },
  next: { said: ", not started", row: "text-muted-foreground", mark: "border-input" },
};

function placeOf(i: number, at: number, waits: boolean): Place {
  if (waits || i > at) return "next";
  return i === at ? "now" : "past";
}

function countIn(step: JobStep, place: Place, done: number): string {
  if (step.total === undefined || place === "next") return "";
  return place === "past" ? plural(step.total, step.unit ?? "part") : counted(step, done);
}

function StepLine({ step, place, done }: { step: JobStep; place: Place; done: number }) {
  const { said, row, mark } = PLACES[place];
  return (
    <li className={cn("flex items-center gap-2.5", row)}>
      <span aria-hidden className={cn("grid size-4 shrink-0 place-items-center rounded-full border-2", mark)}>{place === "past" && <Check className="size-2.5" strokeWidth={3} />}</span>
      <span className="min-w-0 flex-1 wrap-anywhere">{step.name}<span className="sr-only">{said}</span></span>
      <span className="text-xs font-normal text-muted-foreground">{countIn(step, place, done)}</span>
    </li>
  );
}

function StepList({ steps, at, done, waits }: { steps: JobStep[]; at: number; done: number; waits: boolean }) {
  return <ol className="grid gap-1.5">{steps.map((step, i) => <StepLine key={step.name} step={step} place={placeOf(i, at, waits)} done={done} />)}</ol>;
}

function Now({ steps, at = 0, done = 0, now, startedAt, usual, usualMost }: JobPanelProps) {
  const ms = useElapsed(startedAt, true);
  const expect = sayUsual(usual, usualMost, ms / 1000);
  return (
    <div className="grid gap-1">
      <ProgressBar share={shareDone(steps?.[at], done)} label="How far it is" />
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="min-w-0 wrap-anywhere">{steps ? sayStep(steps, at, done) : now}</span>
        <span className="text-xs text-muted-foreground">{startedAt && soFar(ms)}</span>
      </div>
      {expect && <p className="text-xs text-muted-foreground">{expect}</p>}
    </div>
  );
}

const goesFirst = (ahead: number) => (ahead > 0 ? `${ahead === 1 ? "1 other goes" : `${ahead} others go`} first. It starts by itself.` : "It starts by itself in a moment.");

function StopRow({ stop, noStop, halt, waits, ask }: { stop?: StopQuestion; noStop?: string; halt: Halt; waits: boolean; ask: () => void }) {
  if (!stop) return null;
  return (
    <div className="grid justify-items-start gap-2">
      {halt === "refused" && <Note tone="error" title="It could not be stopped" className="w-full">It is still running.</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" busy={halt === "stopping" && "Stopping…"} reason={noStop} onClick={ask}>{waits ? "Take it out of the line" : "Stop"}</Button>
        {noStop && <span className="text-xs text-muted-foreground">{noStop}</span>}
      </div>
    </div>
  );
}

const FIRST_PROBLEMS = 4;

function Problems({ problems }: { problems: JobProblem[] }) {
  const [all, setAll] = React.useState(false);
  return (
    <>
      <ul className="grid list-disc gap-2 pl-4.5">
        {(all ? problems : problems.slice(0, FIRST_PROBLEMS)).map((p, i) => <li key={i} className="wrap-anywhere"><b>{p.what}</b><div className="text-soft-foreground">{p.why}</div></li>)}
      </ul>
      {problems.length > FIRST_PROBLEMS && <Button type="button" variant="link" className="w-fit px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${problems.length.toLocaleString("en-US")}`}</Button>}
    </>
  );
}

function Wrote({ log }: { log: string }) {
  const { button, refused } = useCopyText(log, "what it wrote");
  return (
    <details className="group">
      <summary className="inline-flex min-h-control cursor-pointer list-none items-center gap-1 rounded-sm text-soft-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight aria-hidden className="size-4 transition-transform group-open:rotate-90 motion-reduce:transition-none" />What it wrote
      </summary>
      <div className="mt-1.5 grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
        <pre tabIndex={0} aria-label="What it wrote" className="max-h-80 w-full overflow-auto rounded-sm border bg-muted px-3 py-2.5 font-mono text-code whitespace-pre-wrap wrap-anywhere focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{log}</pre>
        {button}
        {refused}
      </div>
    </details>
  );
}

/** What came of it, in the order it is needed: why, what was left out, the fix, what is still true. */
function Outcome({ text, problems, todo, still }: JobResult) {
  return (
    <>
      {text && <div className="max-w-[70ch] wrap-anywhere">{text}</div>}
      {problems && <Problems problems={problems} />}
      {todo && <div className="max-w-[70ch] wrap-anywhere"><b>What to do:</b> {todo}</div>}
      {still && <div className="text-xs text-muted-foreground wrap-anywhere">{still}</div>}
    </>
  );
}

function Next({ state, actions, onAgain, onClose }: JobPanelProps) {
  if (!actions && !onAgain && !onClose) return null;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {actions}
      {onAgain && <Button type="button" variant={actions ? "outline" : "default"} onClick={onAgain}>{state === "stopped" ? "Start again" : "Try again"}</Button>}
      {onClose && <Button type="button" variant="ghost" onClick={onClose}>Close</Button>}
    </div>
  );
}

function Ended(props: JobPanelProps) {
  const { result } = props;
  return (
    <>
      {result && <Outcome {...result} />}
      <Next {...props} />
      {result?.log && <Wrote log={result.log} />}
    </>
  );
}

/** The cursor goes to the result when the work ends, unless the person is busy elsewhere. */
function useEndInView(live: boolean) {
  const panel = React.useRef<HTMLElement>(null);
  const title = React.useRef<HTMLHeadingElement>(null);
  const was = React.useRef(live);
  React.useEffect(() => {
    const ended = was.current && !live;
    was.current = live;
    if (!ended) return;
    const on = document.activeElement;
    const elsewhere = on && on !== document.body && !panel.current?.contains(on) && !on.closest("[data-slot=sheet]");
    if (!elsewhere) title.current?.focus();
  }, [live]);
  return { panel, title };
}

function Steps({ steps, at = 0, done = 0, state }: JobPanelProps) {
  const waits = state === "waiting";
  return (
    <>
      {steps && <StepList steps={steps} at={at} done={done} waits={waits} />}
      {/* The step is read out when it changes, and not every number. */}
      <span role="status" className="sr-only">{waits ? "Waiting" : (steps?.[at]?.name ?? "Running")}</span>
    </>
  );
}

function Going(props: JobPanelProps & { halt: Halt; ask: () => void }) {
  const { state, ahead = 0, leave, lost, stop, noStop, halt, ask } = props;
  const waits = state === "waiting";
  return (
    <>
      {lost && <Note tone="warn" title="The connection to this page dropped">The work continues on the server. This is how it was when last heard from.</Note>}
      {waits ? <p>{goesFirst(ahead)}</p> : <Now {...props} />}
      <Steps {...props} />
      {leave && <p className="flex gap-2"><Info aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /><span className="min-w-0 wrap-anywhere">{leave}</span></p>}
      <StopRow stop={stop} noStop={noStop} halt={halt} waits={waits} ask={ask} />
    </>
  );
}

/**
 * Work that takes longer than a few seconds: what it does now, for how long,
 * how long it usually takes, whether the page may be left, and what stopping
 * does. When it ends it says what came of it and what to do next.
 */
export function JobPanel(props: JobPanelProps) {
  const { id, state, name, tookMs, result, stop, className } = props;
  const live = isLive(state);
  const { halt, ask, question } = useStop(stop, live);
  const { panel, title } = useEndInView(live);
  React.useEffect(() => (id ? jobOnScreen(id, !live) : undefined), [id, live]);
  return (
    <section ref={panel} aria-label={name} data-slot="job" className={cn("grid grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border bg-card p-4", className)}>
      <div className="grid gap-1.5">
        <div className={LINE}>
          <Status word={jobWord(state)} />
          {!live && tookMs !== undefined && <span className="text-xs text-muted-foreground">{sayTook(state, tookMs)}</span>}
        </div>
        <h3 ref={title} tabIndex={-1} className="text-base font-semibold wrap-anywhere outline-none">{live ? name : (result?.title ?? name)}</h3>
      </div>
      {live ? <Going {...props} halt={halt} ask={ask} /> : <Ended {...props} />}
      {question}
    </section>
  );
}

export interface JobRowProps {
  state: JobState;
  name: string;
  /** What it does now, or why it ended as it did. */
  why?: React.ReactNode;
  /** From 0 to 100. Null when nothing is counted. */
  share?: number | null;
  startedAt?: string | Date;
  tookMs?: number;
  stop?: StopQuestion;
  onOpen?: () => void;
}

const soFar = (ms: number) => ms < 1000 ? "Just started" : `${sayDuration(Math.floor(ms / 1000) * 1000)} so far`;

function RowTime({ state, startedAt, tookMs }: Pick<JobRowProps, "state" | "startedAt" | "tookMs">) {
  const runs = state === "running";
  const ms = useElapsed(startedAt, runs);
  const took = isLive(state) || tookMs === undefined ? "" : `took ${sayDuration(tookMs)}`;
  return <span className="pt-1.5 text-xs text-muted-foreground max-md:flex-1">{runs && startedAt ? soFar(ms) : took}</span>;
}

/** One line for a piece of work, in a list of several or on the page it changes. */
export function JobRow({ state, name, why, share = null, startedAt, tookMs, stop, onOpen }: JobRowProps) {
  const live = isLive(state);
  const { halt, ask, question } = useStop(stop, live);
  return (
    <div data-slot="job-row" className="flex items-start gap-3 border-b py-3 last:border-b-0 max-md:flex-wrap">
      <div className="grid min-w-0 flex-1 gap-1 max-md:basis-full">
        <span className="line-clamp-2 font-semibold wrap-anywhere">{name}</span>
        <Status word={jobWord(state)} why={halt === "refused" ? "It could not be stopped. It is still running." : why} />
        {state === "running" && <ProgressBar share={share} label={`How far “${name}” is`} className="mt-1 max-w-150" />}
      </div>
      <RowTime state={state} startedAt={startedAt} tookMs={tookMs} />
      {live && stop && <Button type="button" variant="outline" aria-label={`Stop: ${name}`} busy={halt === "stopping" && "Stopping…"} onClick={ask}>Stop</Button>}
      {!live && onOpen && <Button type="button" variant="outline" aria-label={`Open: ${name}`} onClick={onOpen}>Open</Button>}
      {question}
    </div>
  );
}
