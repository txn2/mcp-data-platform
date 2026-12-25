import { http, HttpResponse } from "msw";

import type { Job, JobKind, JobStepId } from "@/api/applications/jobs";
import { ME } from "../data/apps";
import { problem } from "./answers";

// Work on an application that goes on after its request (internal/application/
// appjobs). A step takes as many looks as `pace` says, so that a page shows
// each of them and a test does not wait.

export interface Outcome {
  status: number;
  body: object;
  /** Where it was when it was refused. */
  at?: Pick<Job, "step" | "done" | "of">;
}

interface Work {
  kind: JobKind;
  application: string;
  environment?: string;
  steps: { step: JobStepId; of?: number }[];
  /** Does it, and says what came of it. Left out of the steps after the one it `stopsAt`. */
  finish: () => Outcome;
  stopsAt?: JobStepId;
}

export const mockPace = { looks: 2 };
const jobs = new Map<string, { job: Job; work: Work; looked: number; finish: () => void }>();
let made = 0;

const PREFIX = "/api/v1/portal/application-jobs";

function start(work: Work) {
  const id = `job-${++made}`;
  const job: Job = { id, kind: work.kind, application: work.application, environment: work.environment, status: "running", step: work.steps[0]!.step, started_by: ME, started_at: new Date().toISOString() };
  const finish = () => {
    if (job.status !== "running") return;
    const answer = work.finish();
    job.status = answer.status < 400 ? "done" : "failed";
    if (answer.status >= 400 && work.stopsAt) job.step = work.stopsAt;
    Object.assign(job, answer.at);
    job.answer = { status: answer.status, body: answer.body };
  };
  jobs.set(id, { job, work, looked: 0, finish });
  return job;
}

/** One more look at it: on to the next step, or to its end. */
function look(id: string): Job | undefined {
  const found = jobs.get(id);
  if (!found) return undefined;
  const { job, work } = found;
  const at = mockPace.looks ? Math.floor(found.looked++ / mockPace.looks) : work.steps.length;
  const step = work.steps[at];
  if (!step || step.step === work.stopsAt) found.finish();
  else Object.assign(job, { step: step.step, of: step.of, done: step.of ? Math.min(step.of, Math.round((found.looked % mockPace.looks || mockPace.looks) / mockPace.looks * step.of)) : undefined });
  return job;
}

/** Answers with a job when the page asked for one, and with the end of the work otherwise. */
export function answerWork(request: Request, work: Work) {
  if (request.headers.get("Prefer") === "respond-async") return HttpResponse.json({ ...start(work) }, { status: 202 });
  const { status, body } = work.finish();
  return status >= 400 ? HttpResponse.json(body, { status }) : HttpResponse.json(body);
}

export const newestJob = (application: string) => [...jobs.values()].filter((j) => j.job.application === application).pop()?.job ?? null;

export const refusedWork = (status: number, detail: string, more: object = {}): Outcome => ({ status, body: { type: "about:blank", title: detail, status, detail, ...more } });

export const jobHandlers = [
  http.get(`${PREFIX}/:id`, ({ params }) => {
    const job = look(String(params.id));
    return job ? HttpResponse.json({ ...job }) : problem(404, "There is no such job.");
  }),
];
