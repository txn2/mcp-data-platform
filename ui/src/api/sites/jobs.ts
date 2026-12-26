import { useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import { post, siteKey, sitePath } from "./base";

// Long work on a site: publishing, copying a website, taking a picture and
// checking addresses. It goes on when the page is closed.

export interface SiteJob<R = unknown> {
  id: string;
  kind: "publish" | "crawl" | "capture" | "check";
  status: "running" | "done" | "failed" | "stopped";
  phase: string;
  step: number;
  steps: number;
  environment: string;
  source: string;
  done: number;
  total: number;
  pages: number;
  bytes: number;
  skipped_count: number;
  skipped: { address: string; reason: string }[];
  /** The pages that have forms. */
  forms: { page: string; forms: number }[];
  left_over?: number;
  redirects: number;
  /** The release it made. */
  release: number;
  error?: string;
  result?: R;
  created_by: string;
  created_at: string;
  updated_at?: string;
}

const EVERY = 1_000;
/** Work that makes a release. The others only look. */
const CHANGES: SiteJob["kind"][] = ["publish", "crawl"];
export const makesRelease = (job: Pick<SiteJob, "kind">) => CHANGES.includes(job.kind);
const jobPath = (site: string, id: string, rest = "") => sitePath(site, `/jobs/${encodeURIComponent(id)}${rest}`);

/** Follows one job until it ends, and then reads the site again when it changed it. */
export function useSiteJob<R>(site: string, id: string | null | undefined, onEnd?: (job: SiteJob<R>) => void) {
  const qc = useQueryClient();
  const query = useQuery({
    queryKey: [...siteKey(site), "job", id],
    enabled: Boolean(id),
    queryFn: () => apiFetch<SiteJob<R>>(jobPath(site, id!)),
    refetchInterval: (q) => (!q.state.data || q.state.data.status === "running" ? EVERY : false),
  });
  const said = useRef<string>(undefined);
  const job = query.data;
  useEffect(() => {
    if (!job || job.status === "running" || said.current === job.id) return;
    said.current = job.id;
    onEnd?.(job);
    if (CHANGES.includes(job.kind)) void qc.invalidateQueries({ queryKey: siteKey(site), predicate: (q) => !q.queryKey.includes("job") });
  }, [job, onEnd, qc, site]);
  return query;
}

/** What is being published now. Only for people who manage the site. */
export const useRunningJobs = (site: string, enabled: boolean) =>
  useQuery({
    queryKey: [...siteKey(site), "jobs"],
    enabled,
    queryFn: () => apiFetch<{ jobs: SiteJob[] }>(sitePath(site, "/jobs")),
    refetchInterval: (q) => ((q.state.data?.jobs.length ?? 0) > 0 ? 2_000 : false),
  });

/** What was finished and nobody has looked at. */
export const useJobResults = (site: string, enabled: boolean) =>
  useQuery({ queryKey: [...siteKey(site), "job-results"], enabled, queryFn: () => apiFetch<{ items: SiteJob[] }>(sitePath(site, "/jobs/results")) });

export const readJob = <R = unknown>(site: string, id: string) => apiFetch<SiteJob<R>>(jobPath(site, id));
export const stopJob = (site: string, id: string) => post(jobPath(site, id, "/stop"));
export const seenJob = (site: string, id: string) => post(jobPath(site, id, "/seen"));
