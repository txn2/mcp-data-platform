import { useState } from "react";

import { stopJob, useSiteJob, type SiteJob } from "@/api/sites/jobs";
import { useCaptures, useTakePicture, type CaptureAsk } from "@/api/sites/captures";
import { DEV, environmentOf, type Site, type SiteEnvironment } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { JobPanel, type JobResult } from "@/components/ui/job";
import { Sheet } from "@/components/ui/sheet";
import { plural, sayCount } from "@/lib/values";
import type { DialogProps } from "../frame/dialogs";
import { quoted, wordsOf } from "../words";
import { askOf, NEW_FORM, type CaptureForm } from "./captureForm";
import { CaptureFormSheet } from "./CaptureFormSheet";
import { CaptureResult } from "./CaptureResult";

type At = { show: "form"; more?: boolean } | { show: "job"; id: string } | { show: "picture"; id: string };

/** A picture of a page, on the screens the person chose, and what is wrong with it (#3385). */
export function CaptureSheet({ site, asked, onClose, onNavigate }: DialogProps) {
  const e = environmentOf(site, asked.environment ?? DEV);
  const [at, setAt] = useState<At>({ show: "form" });
  const [form, setForm] = useState<CaptureForm>({ ...NEW_FORM, path: asked.path ?? "/" });
  const take = useTakePicture(site.name, asked.environment ?? DEV);
  const earlier = useCaptures(site.name).data?.items[0];
  if (!e) return null;
  const send = (next: CaptureForm) => {
    setForm(next);
    take.mutate(askOf(next), { onSuccess: (job) => setAt({ show: "job", id: job.id }) });
  };
  if (at.show === "job") return <Taking site={site} environment={e} id={at.id} ask={askOf(form)} again={take.isPending} onDone={(id) => setAt({ show: "picture", id })} onAgain={() => send(form)} onEdit={() => setAt({ show: "form", more: true })} onClose={onClose} />;
  if (at.show === "picture") return <CaptureResult site={site} id={at.id} form={form} starting={take.isPending} error={take.error} onTake={send} onEdit={(next, more) => { setForm(next); setAt({ show: "form", more }); }} onOpen={(id) => setAt({ show: "picture", id })} onNavigate={onNavigate} onClose={onClose} />;
  return <CaptureFormSheet site={site} environment={e} form={form} more={at.more === true} busy={take.isPending} error={take.error} onTake={send} onClose={onClose} onEarlier={earlier && (() => setAt({ show: "picture", id: earlier.id }))} />;
}

const LOOKING = "Looking for accessibility problems";
const stepsOf = (a: CaptureAsk): string[] => ["Opening the page", ...(a.steps?.length ? [`Doing ${plural(a.steps.length, "step")}`] : []), a.sizes ? "Taking three pictures" : "Taking the picture", ...(a.accessibility ? [LOOKING] : [])];

interface TakingProps {
  site: Site;
  environment: SiteEnvironment;
  id: string;
  ask: CaptureAsk;
  again: boolean;
  onDone: (shot: string) => void;
  onAgain: () => void;
  onEdit: () => void;
  onClose: () => void;
}

/** How taking the picture ended without one, or that it still runs. */
function endOf(job: SiteJob | undefined, error: Error | null): { state: "running" | "stopped" | "failed"; result?: JobResult } {
  if (job?.status === "stopped") return { state: "stopped", result: { title: "You stopped taking the picture", still: "No picture was saved." } };
  if (job ? job.status === "failed" : error !== null) return { state: "failed", result: { title: "The picture was not taken", text: job?.error ?? wordsOf(error) } };
  return { state: "running" };
}

function Taking({ site, environment, id, ask, again, onDone, onAgain, onEdit, onClose }: TakingProps) {
  const read = useSiteJob<{ shot: string }>(site.name, id, (job) => job.status === "done" && job.result && onDone(job.result.shot));
  const job = read.data;
  const end = endOf(job, read.error);
  const steps = stepsOf(ask);
  return (
    <Sheet open kind="small" onClose={onClose} title="Take a picture of a page" about={`${quoted(site.name)}, ${environment.name}, release ${sayCount(environment.release)}`} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
      <JobPanel
        id={id}
        className="border-0 p-0"
        {...end}
        name={`Taking a picture of ${ask.path}`}
        steps={steps.map((name) => ({ name }))}
        at={Math.min(steps.length - 1, job?.step ?? 0)}
        startedAt={job?.created_at}
        usual="After 45 seconds, the picture is taken as the page is then."
        stop={{ title: "Stop taking the picture?", text: "No picture is kept.", act: "Stop", run: () => stopJob(site.name, id).then(() => void read.refetch()) }}
        actions={end.state !== "running" && <><Button type="button" busy={again && "Starting…"} onClick={onAgain}>Try again</Button><Button type="button" variant="outline" onClick={onEdit}>Change the picture…</Button></>}
      />
    </Sheet>
  );
}
