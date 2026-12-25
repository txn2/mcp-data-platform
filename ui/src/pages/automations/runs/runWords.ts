import type { ListedRun, RunResult } from "@/api/automations/types";
import type { Tone } from "@/lib/status";
import { sayDuration } from "@/lib/values";
import { sayFailure } from "../list/listWords";

// What the pages say about one run.

export const RESULT: Record<RunResult, { word: string; tone: Tone }> = {
  failed: { word: "Failed", tone: "bad" },
  refused: { word: "Refused", tone: "bad" },
  not_responding: { word: "Not responding", tone: "warn" },
  waiting: { word: "Waiting for approval", tone: "warn" },
  running: { word: "Running", tone: "go" },
  queued: { word: "Waiting", tone: "wait" },
  skipped: { word: "Skipped", tone: "off" },
  skipped_backlog: { word: "Skipped, too many were waiting", tone: "off" },
  stopped: { word: "Stopped", tone: "off" },
  declined: { word: "Declined", tone: "off" },
  withdrawn: { word: "Withdrawn", tone: "off" },
  expired: { word: "Expired", tone: "off" },
  approved: { word: "Approved", tone: "ok" },
  done: { word: "Done", tone: "ok" },
};
export const RESULTS = Object.keys(RESULT) as RunResult[];

type Run = Pick<ListedRun, "result" | "failure" | "note" | "looked_at" | "works_again" | "progress" | "stopping" | "started_at" | "created_at" | "duration_ms" | "fires">;

export const hasFailed = (r: Pick<Run, "result">) => r.result === "failed" || r.result === "refused";
/** A failure that somebody dealt with, or that passed by itself, need not stand out. */
export const isQuiet = (r: Run) => hasFailed(r) && Boolean(r.works_again || r.looked_at);

export function sayResult(r: Run): string {
  if (r.stopping) return "Stopping";
  const { word } = RESULT[r.result];
  if (!hasFailed(r)) return word;
  if (r.works_again) return `${word}, works again`;
  return r.looked_at ? `${word}, looked at` : word;
}

const sayProgress = ({ message, done, total }: NonNullable<Run["progress"]>) => message || (done !== undefined && total !== undefined ? `${done} of ${total}` : undefined);

/** Why it ended so, or what it is doing now. */
export function sayWhy(r: Run): string | undefined {
  if (r.failure) return sayFailure(r.failure);
  if (r.progress) return sayProgress(r.progress);
  if (r.result === "queued") return "It starts when another run has finished.";
  // The note of a failure is what a person wrote about it.
  return r.note;
}

/** "3 min so far" while it runs. Nothing for one that did not start. */
export function sayTook(r: Run): string {
  if (r.result === "running" || r.result === "not_responding") return `${sayDuration(Date.now() - new Date(r.started_at ?? r.created_at).getTime())} so far`;
  return r.duration_ms ? sayDuration(r.duration_ms) : "";
}
