import type { ReactNode } from "react";

import type { RunFlow } from "@/api/automations/flow";
import { useHandlersOf } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { sayFailure } from "../list/listWords";
import { WaitingVersion } from "../ofHandlers/WaitingVersion";
import type { One } from "../page/useOne";
import { linkTo, toRun } from "../routes";
import { isGoing, stepNow } from "./runOnSteps";
import type { Flow } from "./told";

// What needs attention stands above the steps, so that it is seen first.

/** A button beside a link looks like it. */
export const LIKE_LINK = "px-0 font-normal no-underline hover:underline";

const LONG = 300;
const LAST = /([^\n]+)\s*$/;
/** The message under the places in the code that led to it. */
const lastLine = (text = "") => {
  const said = LAST.exec(text)?.[1] ?? "";
  return said.length > LONG ? `${said.slice(0, LONG - 1)}…` : said;
};

const Links = ({ children }: { children: ReactNode }) => <div className="mt-0.5 flex flex-wrap items-center gap-x-4">{children}</div>;

const numberOf = (flow: Flow | undefined, id: string | undefined) => flow?.steps.find((s) => s.id === id)?.item.no;

/** The way to the step where the run failed. */
function ToStep({ flow }: { flow?: Flow }) {
  const no = numberOf(flow, flow?.failed);
  if (!flow || no === undefined) return null;
  const show = () => {
    flow.select(flow.failed);
    // Its stage may have to open before it is there.
    requestAnimationFrame(() => {
      const step = document.getElementById(`step-${flow.failed}`);
      step?.scrollIntoView?.({ block: "center" });
      step?.focus({ preventScroll: true });
    });
  };
  return <Button type="button" variant="link" className={LIKE_LINK} onClick={show}>Show step {sayCount(no)}</Button>;
}

const at = (flow: Flow | undefined) => {
  const no = numberOf(flow, flow?.failed);
  return no === undefined ? "" : ` at step ${sayCount(no)}`;
};

/** The last run failed, and nobody has looked at it. */
export function LastFailed({ one, flow, version }: { one: One; flow?: Flow; /** Of the run, where the steps are those of another. */ version?: number }) {
  const { row, can, id, base, go } = one;
  const run = row.last_run;
  if (!run || run.status !== "failed" || run.looked_at) return null;
  const to = toRun(id, run.id, base);
  return (
    <Note tone="error" title={`The last run failed${at(flow)}`}>
      <p>{sayFailure(run.failure)}{version !== undefined && ` It used version ${sayCount(version)}, and the steps below are those of version ${sayCount(row.version)}.`}</p>
      {can && <Links><ItemLink name="Open the run" href={linkTo(to)} onOpen={() => go(to)} /><ToStep flow={flow} /></Links>}
    </Note>
  );
}

const GUARDS = ["policy", "transform", "watch"];
export const isGuard = ({ row }: Pick<One, "row">) => row.starts.some((s) => GUARDS.includes(s.type));

/** A version that an administrator has to approve before it is used. */
export function Waiting({ one }: { one: One }) {
  const handlers = useHandlersOf(one.id, one.can && isGuard(one)).data?.handlers;
  return handlers ? <WaitingVersion one={one} handlers={handlers} /> : null;
}

/** What has to be known about the run in the address before its steps are read. */
export function RunNotes({ one, run, flow }: { one: One; run: RunFlow; flow?: Flow }) {
  const now = numberOf(flow, stepNow(run));
  return (
    <>
      {run.cause === "refused" ? <Note tone="error" title="This run was refused before its first step">{lastLine(run.error)}</Note>
        : run.unplaced ? <Note title="The results of this run cannot be shown on the steps">It is from before the platform recorded which step made which call.</Note>
        : run.status === "failed" ? <Note tone="error" title={`This run failed${at(flow)}`}><p>{lastLine(run.error)}</p><Links><ToStep flow={flow} /></Links></Note>
        : isGoing(run) ? <Note title="This run is not finished">{now !== undefined && `It is at step ${sayCount(now)}.`}</Note> : null}
      {run.version !== one.full.contract.version && <Note title={`These are the steps of version ${sayCount(run.version)}, which this run used`}>The newest version is {sayCount(one.row.version)}.</Note>}
    </>
  );
}

/** Calls that belong to no step. */
export function OtherCalls({ run }: { run: RunFlow }) {
  const n = run.other_calls?.length ?? 0;
  if (n === 0 || run.unplaced) return null;
  const tools = [...new Set(run.other_calls!.map((c) => c.tool))];
  return <p className="text-muted-foreground wrap-anywhere">{plural(n, "more call")} of this run {n === 1 ? "is" : "are"} not on a step, because the code chooses the tool while it runs: {tools.map((t, i) => <span key={t}>{i > 0 && ", "}<code className="font-mono text-code">{t}</code></span>)}.</p>;
}

export const sayRunOf = (when: string | undefined) => (when ? `Run of ${sayWhen(new Date(when))}` : "One run");
