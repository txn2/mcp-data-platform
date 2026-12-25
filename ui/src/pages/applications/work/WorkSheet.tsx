import type { Job } from "@/api/applications/jobs";
import { Button } from "@/components/ui/button";
import type { JobResult } from "@/components/ui/job";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { Buttons, refusal } from "./buttons";
import { WorkPanel, type Work, type WorkStep } from "./work";

// The window of work that is asked about first: what it will change, then its
// steps while it runs, then what came of it.

export interface Running {
  /** "Releasing 16 to dev" */
  name: string;
  steps: WorkStep[];
  /** How long it takes. */
  usual: string;
  /** What becomes of it when the window is closed. */
  leave: string;
  result: (job: Job) => JobResult;
  /** What to do with the result, for a job that ended. */
  actions: (job: Job) => React.ReactNode;
}

export interface Question {
  about: React.ReactNode;
  onSubmit: () => void;
  act: string;
  doing: string;
  reason?: string;
  destructive?: boolean;
  /** Said when it did not start: what did not happen, and what is still so. */
  refused: string;
  still?: React.ReactNode;
  body: React.ReactNode;
}

export function WorkSheet({ work, title, running, question, onClose }: { work: Work; title: string; running: Running; question: Question; onClose: () => void }) {
  const { job, starting, refused } = work;
  const close = () => { work.leave(); onClose(); };
  if (job) {
    const { actions, ...panel } = running;
    return <Sheet open title={question.act} onClose={close} dirty={false}><WorkPanel {...panel} work={work} actions={actions(job)} /></Sheet>;
  }
  const { act, doing, reason, destructive, body, about, onSubmit } = question;
  return (
    <Sheet
      open
      title={title}
      about={about}
      onClose={close}
      dirty={false}
      busy={starting}
      onSubmit={onSubmit}
      failure={refusal(question.refused, refused, question.still)}
      footer={<Buttons onClose={close} act={act} busy={starting} doing={doing} again={refused !== null} reason={reason} destructive={destructive} />}
    >
      {body}
    </Sheet>
  );
}

/** Until it is known what would change, nothing can be started. */
export function NotYet({ title, what, still, failed, onRetry, onClose }: { title: string; /** "What would change in prod" */ what: string; still: string; failed: boolean; onRetry: () => void; onClose: () => void }) {
  return (
    <Sheet open title={title} onClose={onClose} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {failed ? <NotLoaded small what={what} still={still} onRetry={onRetry} /> : <Loading />}
    </Sheet>
  );
}
