import { http, HttpResponse } from "msw";

import type { SiteJob } from "@/api/sites/jobs";
import { ME, nextId, type MockJob, type MockSite } from "../../data/siteStore";
import { problem } from "../answers";
import { done, forSite, SITES_BASE } from "./about";

// Work on a site that takes a while. It goes on by the clock, so it ends also
// when nobody asks about it.

/** How long one step takes. A test sets it so that work is done at the first look. */
export const jobPace = { ms: 1_300 };
const PHASES = ["Reading files", "Writing files", "Rendering", "Switching dev to the new release"];
/** localStorage["mock-job"] = "hold" keeps work at its second step, to look at it. */
const held = () => globalThis.localStorage?.getItem("mock-job") === "hold";

const isOnce = (kind: SiteJob["kind"]) => kind === "check" || kind === "capture";

export function startJob(s: MockSite, kind: SiteJob["kind"], more: Partial<MockJob>) {
  const phases = kind === "crawl" ? ["Copying pages", ...PHASES.slice(1)] : PHASES;
  const job: MockJob = {
    id: nextId("sjob"), kind, status: "running", phase: isOnce(kind) ? "" : phases[0]!, step: 1, steps: isOnce(kind) ? 1 : 4, environment: "dev", source: "", done: 0, total: 0, pages: 0, bytes: 0, skipped_count: 0, skipped: [], forms: [], redirects: 0, release: 0, created_by: ME, created_at: new Date().toISOString(), ...more,
  };
  s.jobs.push(job);
  return HttpResponse.json(viewOf(job), { status: 202 });
}

/** Where it is by now. */
function advance(job: MockJob) {
  if (job.status !== "running") return job;
  const at = (Date.now() - new Date(job.created_at).getTime()) / jobPace.ms;
  const step = held() ? 2 : Math.min(job.steps, Math.floor(at) + 1);
  if (!held() && at >= job.steps) {
    Object.assign(job, { status: "done", step: job.steps, done: job.total, updated_at: new Date().toISOString(), ...job.apply?.() });
    return job;
  }
  const phases = job.kind === "crawl" ? ["Copying pages", ...PHASES.slice(1)] : PHASES;
  return Object.assign(job, { step, phase: isOnce(job.kind) ? job.phase : phases[step - 1], done: Math.round(job.total * (held() ? 0.5 : at % 1)) });
}

function viewOf({ apply: _apply, seen: _seen, ...job }: MockJob): SiteJob {
  return job;
}

const find = (s: MockSite, id: unknown) => {
  const job = s.jobs.find((j) => j.id === id);
  return job && advance(job);
};

export const siteJobHandlers = [
  http.get(`${SITES_BASE}/:site/jobs`, forSite("manage", (s) => HttpResponse.json({ jobs: s.jobs.map(advance).filter((j) => !isOnce(j.kind) && j.status === "running").map(viewOf) }))),
  http.get(`${SITES_BASE}/:site/jobs/results`, forSite("manage", (s) => HttpResponse.json({ items: s.jobs.map(advance).filter((j) => !isOnce(j.kind) && j.status !== "running" && !j.seen).reverse().map(viewOf) }))),
  http.get(`${SITES_BASE}/:site/jobs/:id`, forSite("open", (s, _r, { id }) => {
    const job = find(s, id);
    return job ? HttpResponse.json(viewOf(job)) : problem(404, "there is no such work, or it is too long ago");
  })),
  http.post(`${SITES_BASE}/:site/jobs/:id/stop`, forSite("open", (s, _r, { id }) => {
    const job = find(s, id);
    if (job?.status === "running") job.status = "stopped";
    return done();
  })),
  http.post(`${SITES_BASE}/:site/jobs/:id/seen`, forSite("manage", (s, _r, { id }) => {
    const job = find(s, id);
    if (job) job.seen = true;
    return done();
  })),
];
