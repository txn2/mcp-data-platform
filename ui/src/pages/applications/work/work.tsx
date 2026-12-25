import { useEffect, useRef, useState } from "react";

import { useFollowed, useJob, type Job, type JobStepId } from "@/api/applications/jobs";
import type { MigrationFailure, Refusal } from "@/api/applications/types";
import { CodeBlock } from "@/components/ui/code";
import { JobPanel, type JobResult } from "@/components/ui/job";
import type { JobState } from "@/lib/job";
import type { JobEnd } from "@/lib/jobFollow";
import { sentence } from "../words";

// Work on an application that a page starts and shows to its end: a release, a
// promotion, going back, preparing and importing.

export interface Work {
  job?: Job;
  /** It could not be asked about just now. */
  lost: boolean;
  starting: boolean;
  /** Why it was not started. */
  refused: Refusal & { message?: string } | null;
  start: (send: () => Promise<Job>) => void;
  /** Shows work that is running already. */
  take: (job: Job) => void;
  /** Its window closes. What still runs is said at the bottom when it ends. */
  leave: () => void;
  again: () => void;
}

/** `sayEnd` is what is said when the person is on another page by then. */
export function useWork(sayEnd: (job: Job) => JobEnd, onEnd?: (job: Job) => void): Work {
  const [id, setId] = useState<string | null>(null);
  const [first, setFirst] = useState<Job>();
  const [starting, setStarting] = useState(false);
  const [refused, setRefused] = useState<Work["refused"]>(null);
  const { job = first, lost } = useJob(id);
  const follow = useFollowed();
  const told = useRef("");
  const take = (next: Job) => { setFirst(next); setId(next.id); };
  useEffect(() => {
    if (!job || job.status === "running" || told.current === job.id) return;
    told.current = job.id;
    onEnd?.(job);
  }, [job, onEnd]);
  return {
    job, lost, starting, refused, take,
    start: (send) => {
      setStarting(true);
      setRefused(null);
      send().then(take, (e: Error & { body?: Refusal }) => setRefused({ message: e.message, ...e.body })).finally(() => setStarting(false));
    },
    leave: () => { if (job?.status === "running") follow(job, sayEnd); },
    again: () => { setId(null); setFirst(undefined); setRefused(null); },
  };
}

const STATE: Record<Job["status"], JobState> = { running: "running", done: "done", failed: "failed", stopped: "stopped" };

export interface WorkStep {
  id: JobStepId;
  name: string;
  /** What it counts: "migration". */
  unit?: string;
  total?: number;
}

/** The step it is at. A step this page does not list belongs to the one before it. */
function placeOf(steps: WorkStep[], { step }: Job, last: number): number {
  const at = steps.findIndex((s) => s.id === step);
  return at < 0 ? last : at;
}

export const refusalIn = (job: Job): Refusal => (job.answer?.body as Refusal | undefined) ?? {};

/** The work while it runs, and what came of it. */
export function WorkPanel({ work: { job, lost }, name, steps, leave, result, actions, usual }: {
  work: Work;
  name: string;
  steps: WorkStep[];
  leave: string;
  result: (job: Job) => JobResult;
  actions?: React.ReactNode;
  usual?: string;
}) {
  const last = useRef(0);
  if (!job) return null;
  const at = placeOf(steps, job, last.current);
  last.current = at;
  const live = job.status === "running";
  return (
    <JobPanel
      id={job.id}
      state={STATE[job.status]}
      name={name}
      steps={steps.map((s, i) => ({ name: s.name, ...(i === at && job.of ? { total: job.of, unit: s.unit } : s.total ? { total: s.total, unit: s.unit } : {}) }))}
      at={at}
      done={job.done}
      startedAt={job.started_at}
      usual={usual}
      leave={leave}
      lost={lost}
      result={live ? undefined : result(job)}
      actions={live ? undefined : actions}
      className="border-0 p-0"
    />
  );
}

/** What the database said of a migration it refused, for the person who can correct it. */
export function DatabaseSaid({ failure }: { failure: MigrationFailure }) {
  const { message, detail, hint, sql, statement, statements } = failure;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <p><b>The database said:</b> {[message, detail, hint].filter(Boolean).map((t) => sentence(t!)).join(" ")}</p>
      {sql && <CodeBlock title={statements && statements > 1 ? `Statement ${statement} of ${statements} in migration ${failure.migration}` : `Migration ${failure.migration}`} text={sql} language="SQL" />}
    </div>
  );
}

/** Nobody knows how far work came that the server stopped in the middle of. */
export const STOPPED = "The server was restarted while it ran, so nobody knows how far it came. Look at what the application shows now before you start it again.";
