import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import { followJob, type JobEnd } from "@/lib/jobFollow";
import { APPLICATIONS } from "./list";

// Work on an application that takes a while: a release, a promotion, going
// back, preparing it and importing one. It goes on when its page is left.

export type JobKind = "import" | "release" | "promote" | "rollback" | "prepare";
export type JobStepId = "checking" | "creating" | "parts" | "migrations" | "switching" | "releasing" | "testing" | "saving";

export interface Job {
  id: string;
  kind: JobKind;
  application: string;
  environment?: string;
  /** stopped: the platform stopped while it ran, and nobody knows how far it came. */
  status: "running" | "done" | "failed" | "stopped";
  step: JobStepId;
  done?: number;
  of?: number;
  started_by: string;
  started_at: string;
  finished_at?: string;
  /** What the request would have answered. Told only to who started it. */
  answer?: { status: number; body: unknown };
}

const LOOKS_AGAIN = 1_000;
export const jobPath = (id: string) => `/application-jobs/${encodeURIComponent(id)}`;

/** Sends something that takes a while. The answer is the job, which goes on. */
export const startJob = (path: string, body?: object, headers: Record<string, string> = {}) =>
  apiFetch<Job>(path, { method: "POST", headers: { Prefer: "respond-async", ...headers }, body: JSON.stringify(body ?? {}) });

/** Follows a job to its end. When it has ended, everything about applications is read again. */
export function useJob(id: string | null) {
  const qc = useQueryClient();
  const read = useQuery({
    queryKey: ["application-job", id],
    queryFn: () => apiFetch<Job>(jobPath(id!)),
    enabled: id !== null,
    refetchInterval: (q) => (q.state.data && q.state.data.status !== "running" ? false : LOOKS_AGAIN),
    refetchIntervalInBackground: true,
  });
  const ended = read.data !== undefined && read.data.status !== "running";
  useEffect(() => {
    if (ended) void qc.invalidateQueries({ queryKey: APPLICATIONS });
  }, [ended, qc]);
  return { job: read.data, lost: read.isError };
}

export const useNewestJob = (app: string, on: boolean) =>
  useQuery({ queryKey: ["application-job", "newest", app], queryFn: () => apiFetch<{ job: Job | null }>(`/applications/${encodeURIComponent(app)}/job`).then((a) => a.job), enabled: on, staleTime: 0 });

/** Says the end of a job at the bottom of the page the person is on, when its own window is closed. */
export function useFollowed() {
  const qc = useQueryClient();
  return (job: Job, say: (job: Job) => JobEnd) =>
    void followJob({
      id: job.id,
      check: async () => {
        const now = await apiFetch<Job>(jobPath(job.id));
        if (now.status === "running") return null;
        void qc.invalidateQueries({ queryKey: APPLICATIONS });
        return say(now);
      },
    });
}
