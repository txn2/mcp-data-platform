import { useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { siteKey, useSiteRefresh } from "@/api/sites/base";
import { readJob, seenJob, type SiteJob } from "@/api/sites/jobs";
import { followJob, type JobEnd } from "@/lib/jobFollow";
import { sayCount } from "@/lib/values";
import { quoted, toSite, type Navigate } from "../words";

/** Whether its result holds something a person has to look at. */
export const hasNews = (job: SiteJob) => job.status !== "done" || job.skipped_count > 0 || job.forms.length > 0;

function sayEnd(site: string, job: SiteJob): string {
  const copy = job.kind === "crawl";
  if (job.status === "done") return copy ? `The website was copied to ${quoted(site)}` : `Release ${sayCount(job.release)} of ${quoted(site)} was published to dev`;
  if (job.status === "stopped") return copy ? "Copying was stopped" : "Publishing was stopped";
  return copy ? `The website could not be copied to ${quoted(site)}` : `The files could not be published to ${quoted(site)}`;
}

/** Follows a publish or a copy, also after its window is closed, and says how it ended. */
export function useFollow(site: string, id: string | undefined, onNavigate: Navigate) {
  const qc = useQueryClient();
  const refresh = useSiteRefresh(site);
  const last = useRef({ refresh, onNavigate });
  useEffect(() => void (last.current = { refresh, onNavigate }));
  useEffect(() => {
    if (!id) return;
    // The card of dev does not know yet that something runs.
    void qc.invalidateQueries({ queryKey: [...siteKey(site), "jobs"] });
    followJob({
      id,
      check: async (): Promise<JobEnd | null> => {
        const job = await readJob(site, id);
        if (job.status === "running") return null;
        if (!hasNews(job)) await seenJob(site, id).catch(() => undefined);
        last.current.refresh();
        return { text: sayEnd(site, job), openLabel: "Open site", open: () => last.current.onNavigate(toSite(site)) };
      },
    });
  }, [id, qc, site]);
}
