import type { FlowStep, RunFlow } from "@/api/automations/flow";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { sayCount, sayDuration } from "@/lib/values";
import { Few } from "../parts/Few";
import { barsOf, callsOf, isGoing, waited } from "./runOnSteps";
import { MarkText } from "./MarkText";
import { DOES, doesOf } from "./stepWords";
import type { Flow } from "./told";

const FIRST = 40;
const MARKS = [0, 0.25, 0.5, 0.75, 1];
const COLUMNS = "grid grid-cols-1 gap-x-4 gap-y-1 md:grid-cols-[17rem_minmax(0,1fr)]";

function Bars({ step, run, whole }: { step: FlowStep; run: RunFlow; whole: number }) {
  const share = (ms: number) => `${(ms / whole) * 100}%`;
  return (
    <span aria-hidden className="relative block h-4 w-full self-center rounded-sm bg-muted">
      {barsOf(callsOf(step.id, run), whole).map((b) => <span key={b.from} className={cn("absolute inset-y-0.5 min-w-0.5 rounded-xs", b.bad ? "bg-destructive" : DOES[doesOf(step)].fill)} style={{ left: share(b.from), width: share(b.to - b.from) }} />)}
    </span>
  );
}

/** When each step was at work in a run, and for how long. */
export function TimeView({ run, flow }: { run: RunFlow; flow: Flow }) {
  const last = run.timeline.reduce((most, c) => Math.max(most, c.start_ms + c.duration_ms), 0);
  const whole = Math.max(run.run_ms ?? 0, last, 1);
  const waiting = waited(run.timeline);
  const called = flow.steps.filter(({ id }) => callsOf(id, run).length > 0);
  if (called.length === 0) return <p className="text-muted-foreground">{isGoing(run) ? "The run has not reached a step yet." : "The run did not reach a step, so there are no times to show."}</p>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <p className="text-muted-foreground">The run {isGoing(run) ? "has taken" : "took"} {sayDuration(whole)}{isGoing(run) && " so far"}: {sayDuration(waiting)} waiting for answers and {sayDuration(Math.max(0, whole - waiting))} in its own code.{run.calls_truncated && ` Only the first ${sayCount(run.timeline.length)} calls are shown.`}</p>
      <div className={cn(COLUMNS, "text-xs text-muted-foreground max-md:hidden")} aria-hidden><span /><span className="flex justify-between">{MARKS.map((m) => <span key={m}>{sayDuration(m * whole)}</span>)}</span></div>
      <Few items={called} most={FIRST}>
        {(some) => (
          <ol className="border-t">
            {some.map(({ id, says, item: { no, step } }) => {
              const on = flow.selected?.id === id;
              return (
                <li key={id} className="border-b">
                  <Button type="button" variant="ghost" id={`step-${id}`} aria-pressed={on} onClick={() => flow.select(on ? undefined : id)} className={cn("h-auto w-full rounded-none px-1 py-2 text-left font-normal whitespace-normal", on && "bg-selected")}>
                    <span className={cn(COLUMNS, "w-full")}>
                      <span className="grid min-w-0 gap-0.5"><b className="line-clamp-2 font-medium wrap-anywhere">{sayCount(no)}. {says}</b><MarkText mark={flow.markOf(id)} /></span>
                      <Bars step={step} run={run} whole={whole} />
                    </span>
                  </Button>
                </li>
              );
            })}
          </ol>
        )}
      </Few>
    </div>
  );
}
