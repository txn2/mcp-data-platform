import type { ReactNode } from "react";

import { useSiteJob, seenJob, stopJob, type SiteJob } from "@/api/sites/jobs";
import { useSiteRefresh } from "@/api/sites/base";
import { DEV, environmentOf, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { JobPanel, type JobResult } from "@/components/ui/job";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { JobState, JobStep } from "@/lib/job";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { PHASE_WORDS, phaseWords } from "../environments/words";
import { bareAddress as bare, quoted } from "../words";
import { useSendings, type Sending, stopSending } from "./sending";

export const SENDING = "Uploading the files";
const COPY_STEPS = ["Copying the website", ...PHASE_WORDS.slice(1)];
const STATE: Record<SiteJob["status"], JobState> = { running: "running", done: "done", failed: "failed", stopped: "stopped" };

/** What dev shows when no release was made. */
export function stays(site: Site): string {
  const release = environmentOf(site, DEV)?.release ?? 0;
  return release ? `No release was created. dev still has release ${sayCount(release)}.` : "No release was created. dev still has no release.";
}

export const stopQuestion = (site: Site, copy: boolean, run: () => void | Promise<void>) => ({
  title: copy ? "Stop copying?" : "Stop publishing?", text: stays(site), act: copy ? "Stop copying" : "Stop publishing", run,
});

function Window({ site, copy, onClose, closing = "Close", children }: { site: Site; copy: boolean; onClose: () => void; closing?: string; children: ReactNode }) {
  return (
    <Sheet open kind="small" onClose={onClose} title={copy ? "Copy an existing website" : "Publish files to dev"} about={quoted(site.name)} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>{closing}</Button>}>
      {children}
    </Sheet>
  );
}

const files = (n: number): JobStep => ({ name: SENDING, total: n, unit: "file" });
const next = (site: Site) => (site.environments[0]?.release ?? 0) + 1;

/** The files on their way from this computer. */
export function SendingWindow({ site, sending: s, onClose, onAgain, onRest }: { site: Site; sending: Sending; onClose: () => void; onAgain: () => void; onRest: () => void }) {
  const live = s.state === "sending";
  const close = () => {
    if (!live) useSendings.getState().set(site.name, undefined);
    onClose();
  };
  const result: Record<Exclude<Sending["state"], "sending">, JobResult> = {
    lost: { title: "The connection was lost", text: `${sayCount(s.sent)} of ${plural(s.total, "file")} ${s.total === 1 ? "was" : "were"} uploaded. You can continue with the rest.`, still: stays(site) },
    refused: { title: "The files could not be published", text: s.why, still: stays(site) },
    stopped: { title: "Publishing was stopped", still: stays(site) },
  };
  return (
    <Window site={site} copy={false} onClose={close}>
      <JobPanel
        className="border-0 p-0"
        state={live ? "running" : s.state === "stopped" ? "stopped" : "failed"}
        name={`Publishing release ${sayCount(next(site))}`}
        steps={[files(s.total), ...PHASE_WORDS.map((name) => ({ name }))]}
        at={0}
        done={s.sent}
        leave="Keep this browser tab open until the files are uploaded."
        stop={stopQuestion(site, false, () => stopSending(site.name))}
        result={s.state === "sending" ? undefined : result[s.state]}
        actions={!live && (s.state === "lost" ? <Button type="button" onClick={onRest}>Continue upload</Button> : <Button type="button" onClick={onAgain}>Choose other files…</Button>)}
      />
    </Window>
  );
}

export function sayDone(job: SiteJob): string {
  return `${plural(job.total || job.done, "file")}${job.bytes ? `, ${formatBytes(job.bytes)}` : ""}`;
}

function stepsOf(job: SiteJob): JobStep[] {
  const at = job.step - 1;
  return (job.kind === "crawl" ? COPY_STEPS : phaseWords(job)).map((name, i) => (i === at && job.total > 0 && !(job.kind === "crawl" && i === 0) ? { name, total: job.total, unit: "file" } : { name }));
}

/** What a copy has so far. Nobody knows how many pages a website has until the end. */
const soFar = (job: SiteJob) => `${plural(job.pages, "page")}, ${formatBytes(job.bytes)}${job.skipped_count ? `. ${plural(job.skipped_count, "address", "addresses")} could not be copied` : ""}`;

/** What it says and offers of a release that was made. */
interface Made { result: JobResult; actions: ReactNode; more?: ReactNode }

interface JobWindowProps {
  site: Site;
  id: string;
  copy: boolean;
  onClose: () => void;
  onAgain: (job: SiteJob) => void;
  done: (job: SiteJob) => Made;
}

/** A publish or a copy on the server, from its start to its result. */
export function JobWindow(props: JobWindowProps) {
  const { site, id, copy, onClose } = props;
  const refresh = useSiteRefresh(site.name);
  const read = useSiteJob(site.name, id);
  const job = read.data;
  if (!job) return <Window site={site} copy={copy} onClose={onClose}>{read.isError ? <NotLoaded what="The progress" onRetry={() => void read.refetch()} /> : <Loading label="Loading the progress"><LoadingRows rows={4} /></Loading>}</Window>;
  const close = () => {
    if (job.status !== "running") void seenJob(site.name, id).then(refresh, () => undefined);
    useSendings.getState().follow(site.name, undefined);
    onClose();
  };
  return <Window site={site} copy={copy} onClose={close}>{job.status === "running" ? <Running {...props} job={job} lost={read.isError} onStopped={() => void read.refetch()} /> : <Ended {...props} job={job} />}</Window>;
}

const panelOf = ({ site, id, copy }: JobWindowProps, job: SiteJob) => ({
  id, className: "border-0 p-0", state: STATE[job.status], steps: stepsOf(job), at: job.step - 1, done: job.done, startedAt: job.created_at,
  name: copy ? `Copying ${bare(job.source)}` : `Publishing release ${sayCount(next(site))}`,
});

function Running({ job, lost, onStopped, ...props }: JobWindowProps & { job: SiteJob; lost: boolean; onStopped: () => void }) {
  const { site, id, copy } = props;
  return (
    <JobPanel
      {...panelOf(props, job)}
      lost={lost}
      leave={<>{copy && job.step <= 1 && <span className="block">{soFar(job)}.</span>}You can close this window. The progress is shown on the dev card.</>}
      stop={stopQuestion(site, copy, () => stopJob(site.name, id).then(onStopped))}
    />
  );
}

/** Nothing was made: why, and the way back to the form. */
function unmade({ site, id, copy, onAgain }: JobWindowProps, job: SiteJob): Made {
  const words = copy ? { stopped: "Copying was stopped", failed: "The website could not be copied", again: "Copy again…" } : { stopped: "Publishing was stopped", failed: "The files could not be published", again: "Choose other files…" };
  const again = () => {
    void seenJob(site.name, id).catch(() => undefined);
    onAgain(job);
  };
  const stopped = job.status === "stopped";
  return { result: { title: stopped ? words.stopped : words.failed, text: stopped ? undefined : job.error, still: stays(site) }, actions: <Button type="button" onClick={again}>{words.again}</Button> };
}

function Ended({ job, ...props }: JobWindowProps & { job: SiteJob }) {
  const { result, actions, more } = job.status === "done" ? props.done(job) : unmade(props, job);
  return <><JobPanel {...panelOf(props, job)} result={result} actions={actions} />{more}</>;
}
