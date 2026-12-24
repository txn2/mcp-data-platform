import { plural, sayDuration } from "./values";

// What a person reads of work that takes a while (#3280).

export type JobState = "waiting" | "running" | "done" | "problems" | "failed" | "late" | "stopped";

export interface JobStep {
  name: string;
  /** How many of what there are, when that is known. */
  total?: number;
  /** "file" */
  unit?: string;
}

const WORDS: Record<JobState, string> = {
  waiting: "Waiting",
  running: "Running",
  done: "Done",
  problems: "Done, with problems",
  failed: "Failed",
  late: "Failed",
  stopped: "Stopped",
};

export const jobWord = (state: JobState): string => WORDS[state];

export const isLive = (state: JobState): boolean => state === "waiting" || state === "running";

const number = (n: number) => n.toLocaleString("en-US");

/** "804 of 1,204 files". Never more than there are. */
export const counted = ({ total, unit = "part" }: JobStep, done: number): string =>
  total === undefined ? "" : `${number(Math.min(total, Math.floor(done)))} of ${plural(total, unit)}`;

/** "Step 2 of 4: 804 of 1,204 files" */
export function sayStep(steps: JobStep[], at: number, done: number): string {
  const count = counted(steps[at]!, done);
  return `Step ${at + 1} of ${steps.length}${count && `: ${count}`}`;
}

/** How far a counted step is, from 0 to 100. Null when nothing is counted: no number is made up. */
export const shareDone = (step: JobStep | undefined, done: number): number | null =>
  step?.total ? Math.max(0, Math.min(100, (done / step.total) * 100)) : null;

const SLOW = 1.5;

/** What to expect: the usual time, and that this one is taking longer when it is. */
export function sayUsual(usual: string | undefined, most: number | undefined, seconds: number): string {
  if (most === undefined || seconds <= most * SLOW) return usual ?? "";
  return usual ? `This takes longer than usual. ${usual}` : "It has run for a while, and it is still working.";
}

const IN: Partial<Record<JobState, string>> = { done: "in", problems: "in" };

/** "in 2 min 31 s" for what worked, "after 1 min 7 s" for what did not. */
export const sayTook = (state: JobState, ms: number): string => `${IN[state] ?? "after"} ${sayDuration(ms)}`;
