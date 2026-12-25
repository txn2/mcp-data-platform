import type { RunFlow, StepRun, TimedCall } from "@/api/automations/flow";
import { plural, sayCount, sayDuration } from "@/lib/values";
import { flat, stepsIn, type Item } from "./tree";

// How a run went, on the steps of the version that it ran.

/** Whether what the run did is known for each step. */
export const isPlaced = (run: RunFlow): boolean => !run.unplaced && run.graph.ok && (run.cause !== "refused");
export const isGoing = (run: Pick<RunFlow, "status">): boolean => run.status === "running" || run.status === "pending";

/** The step that a going run is at: the last one that it called. */
export const stepNow = (run: RunFlow): string | undefined => (isGoing(run) ? run.timeline[run.timeline.length - 1]?.node : undefined);

/** Where it failed: a step, a place between the steps, or a function. */
export const failedAt = (run: RunFlow): string | undefined => run.failed_node ?? (run.structure_failed && (stepOfPlace(run, run.structure_failed) ?? run.structure_failed));

const stepOfPlace = ({ graph }: RunFlow, place: string) => graph.structure?.nodes.find((p) => p.id === place)?.step;

export interface Mark {
  state: "ok" | "bad" | "now" | "off";
  text: string;
}

const sayAgain = (n: number) => (n > 0 ? `, ${plural(n, "call")} failed and ${n === 1 ? "was" : "were"} repeated` : "");

function sayFailed({ calls = 1, duration_ms = 0 }: StepRun): string {
  return calls > 1 ? `Failed at call ${sayCount(calls)}` : `Failed after ${sayDuration(duration_ms)}`;
}

function sayDone({ calls = 0, duration_ms: ms = 0, failed_calls: failed = 0, planned_calls: planned = 0 }: StepRun): string {
  if (planned > 0 && planned >= calls) return `${plural(planned, "call")} planned, not sent`;
  if (calls === 0) return "Done";
  return `${calls > 1 ? `${plural(calls, "call")}, ` : ""}${sayDuration(ms)}${sayAgain(failed)}`;
}

const sayNow = ({ calls = 0 }: StepRun) => (calls > 1 ? `${plural(calls, "call")} so far` : "Running now");

/** What one step did in the run. Nothing where the run says nothing of it. */
export function markOf(id: string, kind: string, run: RunFlow): Mark | null {
  const did = run.nodes[id];
  if (failedAt(run) === id) return { state: "bad", text: sayFailed(did ?? {}) };
  if (did?.reached) return stepNow(run) === id ? { state: "now", text: sayNow(did) } : { state: "ok", text: sayDone(did) };
  return kind === "state" ? null : { state: "off", text: isGoing(run) ? "Not yet" : "Not reached" };
}

/** Whether the run came to anything in it. */
export const wasReached = (item: Item, run: RunFlow): boolean => stepsIn([item]).some(({ id }) => run.nodes[id]?.reached) || flat([item]).some((x) => x.id === failedAt(run));

export const callsOf = (id: string, run: RunFlow): TimedCall[] => run.timeline.filter((c) => c.node === id);

/** A bar for calls that follow each other so closely that they cannot be told apart. */
export interface Bar {
  from: number;
  to: number;
  bad: boolean;
}

const PLACES = 200;

export function barsOf(calls: TimedCall[], whole: number): Bar[] {
  const near = whole / PLACES;
  const bars: Bar[] = [];
  calls.forEach(({ start_ms: from, duration_ms: ms, success }) => {
    const last = bars[bars.length - 1];
    const bad = success === false;
    if (last && !bad && !last.bad && from - last.to < near) last.to = Math.max(last.to, from + ms);
    else bars.push({ from, to: from + ms, bad });
  });
  return bars;
}

/** How long it waited for answers. Two calls at once are counted once. */
export function waited(timeline: TimedCall[]): number {
  let [sum, until] = [0, 0];
  [...timeline].sort((a, b) => a.start_ms - b.start_ms).forEach(({ start_ms: from, duration_ms: ms }) => {
    sum += Math.max(0, from + ms - Math.max(until, from));
    until = Math.max(until, from + ms);
  });
  return sum;
}
