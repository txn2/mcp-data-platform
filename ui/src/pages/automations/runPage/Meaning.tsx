import type { ReactNode } from "react";
import { CircleStop, Eye, FileCode2, Play } from "lucide-react";

import type { RunDetail, RunMore } from "@/api/automations/run";
import type { Failure, ListedRun, RunResult } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { TextBox, useCopyText } from "@/components/ui/document-parts";
import { ProgressBar } from "@/components/ui/job";
import { ItemLink, When } from "@/components/ui/values";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo, toLine, toRun } from "../routes";
import { hasFailed } from "../runs/runWords";
import { inText } from "../words";

// What became of a run, in plain words, and what to do about it.

export interface Doing {
  again: () => void;
  stop: () => void;
  look: () => void;
  overlap: () => void;
}

interface Props {
  one: One;
  run: RunDetail;
  listed: ListedRun;
  more?: RunMore;
  doing: Doing;
  /** The run that was still going when this one was skipped. */
  before?: string;
}

const Card = ({ bad, children }: { bad?: boolean; children: ReactNode }) => (
  <section aria-label="What happened" className={cn("grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 rounded-lg border bg-card p-3.5", bad && "border-destructive")}>{children}</section>
);
const Buttons = ({ children }: { children: ReactNode }) => <div className="flex flex-wrap gap-2">{children}</div>;

/** The same thing would happen again, so starting it is not the first advice. */
const POINTLESS = ["memory", "worker_lost"];

/** The text of the program itself. It can hold anything, so it is only ever shown as text. */
function ErrorText({ text, open }: { text: string; open: boolean }) {
  const copy = useCopyText(text, "Error message");
  return (
    <details open={open} className="group grid gap-2">
      <summary className="w-fit cursor-pointer rounded-sm font-medium outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:py-3">Error message</summary>
      <div className="mt-2 grid gap-2">
        <TextBox label="Error message"><code className="font-mono text-code">{text}</code></TextBox>
        <div>{copy.button}</div>
        {copy.refused}
      </div>
    </details>
  );
}

function LookedAt({ run }: { run: RunDetail }) {
  const nameOf = usePeople([run.looked_by]);
  if (!run.looked_at) return null;
  return (
    <div className="rounded-md bg-muted px-3 py-2">
      <p><b>Looked at{run.looked_by && ` by ${inText(nameOf(run.looked_by))}`}</b> <span className="text-muted-foreground"><When at={run.looked_at} /></span></p>
      <p className="whitespace-pre-wrap wrap-anywhere">{run.looked_note || <span className="text-muted-foreground">Only the owner, administrators and the person who started the run can read the note.</span>}</p>
    </div>
  );
}

function Line({ one, run, line }: { one: One; run: RunDetail; line: number }) {
  const older = run.version !== one.row.version;
  const to = toLine(one, line, run.version);
  return <Button asChild variant="outline"><a href={linkTo(to)} onClick={(e) => { if (e.metaKey || e.ctrlKey) return; e.preventDefault(); one.go(to); }}><FileCode2 aria-hidden />Go to line {sayCount(line)}{older && ` of version ${sayCount(run.version)}`}</a></Button>;
}

/** A later run of the same automation changes what this failure means. */
function Later({ one, more, looked }: { one: One; more?: RunMore; looked: boolean }) {
  if (!more?.newest_id || looked) return null;
  const to = toRun(one.id, more.newest_id, one.base);
  const link = <ItemLink name="Open the newest run" href={linkTo(to)} onOpen={() => one.go(to)} />;
  if (more.newest_status === "succeeded") return <p className="text-muted-foreground">A newer run has worked. {link}</p>;
  if (more.newest_status === "failed" && !more.newest_looked) return <p className="text-muted-foreground">A newer run has failed too. The automation counts as failing until that one is looked at. {link}</p>;
  return null;
}

/** What an owner can do about a failure. */
function Next({ listed, doing, failure, looked }: Pick<Props, "listed" | "doing"> & { failure: Failure; looked: boolean }) {
  if (!listed.can_change) return null;
  const first = !looked && !POINTLESS.includes(failure.cause ?? "");
  return (
    <>
      {failure.cause === "state_conflict" && <Button type="button" variant="outline" onClick={doing.overlap}>If a run is still active…</Button>}
      <Button type="button" variant="outline" onClick={doing.look}>{looked ? "Change the note…" : <><Eye aria-hidden />Mark as looked at…</>}</Button>
      <Button type="button" className="order-first" variant={first ? "default" : "outline"} onClick={doing.again}><Play aria-hidden />Run again…</Button>
    </>
  );
}

function Failed({ one, run, listed, more, doing, failure }: Props & { failure: Failure }) {
  const looked = Boolean(run.looked_at);
  const text = run.error || failure.message;
  const script = failure.cause === "script";
  return (
    <Card bad={!looked}>
      <p className="max-w-[80ch] wrap-anywhere"><b>{failure.reason}</b> {failure.advice}</p>
      <LookedAt run={run} />
      <Buttons>
        {failure.line !== undefined && <Line one={one} run={run} line={failure.line} />}
        <Next listed={listed} doing={doing} failure={failure} looked={looked} />
      </Buttons>
      <Later one={one} more={more} looked={looked} />
      {text && <ErrorText key={failure.cause} text={text} open={script} />}
    </Card>
  );
}

function Progress({ of: { done, total, message } }: { of: NonNullable<RunDetail["progress"]> }) {
  const known = done !== undefined && total !== undefined && total > 0;
  return (
    <div className="grid max-w-120 gap-1">
      <ProgressBar share={known ? Math.min(100, (done / total) * 100) : null} label={message || "How far it is"} />
      <p className="text-xs text-muted-foreground wrap-anywhere">{[known && `${sayCount(done)} of ${sayCount(total)}`, message].filter(Boolean).join(": ")}</p>
    </div>
  );
}

function Stopping({ run }: { run: RunDetail }) {
  const nameOf = usePeople([run.cancel_requested_by]);
  return <><b>It is stopping.</b> {run.cancel_requested_by && `${nameOf(run.cancel_requested_by)} requested it.`} This takes a few seconds. Data that it has already written is kept.</>;
}

function Going({ run, listed, doing, one }: Props) {
  const says: Partial<Record<RunResult, ReactNode>> = {
    queued: <><b>It has not started yet.</b> {one.full.contract.exclusive === "queue" ? "It starts when the previous run ends." : "It starts in a moment."}</>,
    not_responding: <><b>It has stopped answering.</b> If it does not respond, it is tried again automatically. After several attempts it is marked as failed.</>,
    running: <><b>It is running.</b> This page follows it.</>,
  };
  const stopping = run.cancel_requested;
  return (
    <Card>
      <p>{stopping ? <Stopping run={run} /> : says[listed.result]}</p>
      {run.progress && <Progress of={run.progress} />}
      {listed.can_change && !stopping && <Buttons><Button type="button" variant="outline" onClick={doing.stop}><CircleStop aria-hidden />{listed.result === "queued" ? "Do not start it…" : "Stop…"}</Button></Buttons>}
    </Card>
  );
}

function Stopped({ run }: { run: RunDetail }) {
  const nameOf = usePeople([run.cancel_requested_by]);
  const who = run.cancel_requested_by ? nameOf(run.cancel_requested_by) : "Someone";
  if (!run.started_at) return <><b>{who} canceled it before it started.</b> It wrote nothing.</>;
  return <><b>{who} stopped it.</b> Data that it had already written is kept.</>;
}

const unread = (run: RunDetail) => run.files?.find((f) => !f.approved);

/** It ended without doing the work: why, and what happens now. */
function Without({ run, listed, one, doing, before }: Props) {
  const to = before && toRun(one.id, before, one.base);
  const file = unread(run);
  const says: Partial<Record<RunResult, ReactNode>> = {
    skipped: <><b>It did not run,</b> because the previous run was still active. The next planned run starts as usual. {to && <ItemLink name="Open the previous run" href={linkTo(to)} onOpen={() => one.go(to)} />}</>,
    skipped_backlog: <><b>It did not run,</b> because too many events were already waiting. {run.error}</>,
    stopped: <Stopped run={run} />,
    waiting: file ? <><b>It needs version {sayCount(file.version)} of “{file.name}” approved.</b> It has read nothing from it so far.</> : <><b>{run.plan?.sent ? `${plural(run.plan.sent, "change")} went out, and the rest waits.` : "Nothing was sent yet."}</b> Until someone decides, the schedule starts no other run.</>,
    approved: <><b>It was approved.</b> Another run did the work.</>,
    declined: <><b>It was declined.</b> Nothing was sent.</>,
    expired: <><b>No decision was made in time.</b> Nothing was sent.</>,
    withdrawn: <><b>The request was withdrawn.</b> Nothing was sent.</>,
  };
  const text = says[listed.result];
  if (!text) return null;
  const again = listed.can_change && !["waiting", "approved"].includes(listed.result);
  return (
    <Card>
      <p className="wrap-anywhere">{text}</p>
      {again && (
        <Buttons>
          <Button type="button" variant="outline" onClick={doing.again}><Play aria-hidden />Run again…</Button>
          {listed.result === "skipped" && <Button type="button" variant="outline" onClick={doing.overlap}>If a run is still active…</Button>}
        </Buttons>
      )}
    </Card>
  );
}

const PLAIN: Failure = { reason: "The code stopped.", advice: "One run can fail because of its data, and the next one can work." };

export function Meaning(props: Props) {
  const { listed, more } = props;
  if (hasFailed(listed)) return <Failed {...props} failure={more?.failure ?? { ...PLAIN, cause: props.run.cause }} />;
  if (["running", "queued", "not_responding"].includes(listed.result)) return <Going {...props} />;
  return <Without {...props} />;
}
