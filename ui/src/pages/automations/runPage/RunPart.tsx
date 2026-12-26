import { useState } from "react";
import { ArrowLeft, ChevronDown, ChevronUp, Link, Play, SearchX, Workflow } from "lucide-react";

import { useRun, useRunMore, type RunDetail, type RunMore } from "@/api/automations/run";
import { useRuns } from "@/api/automations/runs";
import type { ListedRun } from "@/api/automations/types";
import { RecordingLeavesOutArguments } from "@/components/ArgumentsNotKept";
import { Button, IconButton } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { Loading, Note, NotLoaded, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { copyLink } from "@/lib/copyLink";
import { useListAddress } from "@/lib/useListAddress";
import { sayCount, sayDate, sayMomentInFull } from "@/lib/values";
import { OverlapSheet } from "../ofRuns/OverlapCard";
import type { One } from "../page/useOne";
import { linkTo, toAutomation, toRun } from "../routes";
import { isQuiet, RESULT, sayResult, sayTook } from "../runs/runWords";
import { useRunDoing } from "../runs/useRunDoing";
import { inText } from "../words";
import { Approval } from "./Approval";
import { asListed } from "./asListed";
import { Attempts } from "./Attempts";
import { Details, GivenValues, Memory } from "./Details";
import { Files } from "./Files";
import { Meaning } from "./Meaning";
import { Messages } from "./Messages";

interface Props {
  one: One;
  run: string;
}

const NONE = 404;
const searchOf = (path: string) => /\?[^#]*/.exec(path)?.[0] ?? "";

/** The list the run was opened from: the address carries what was chosen there. */
function useNeighbours({ one, run }: Props) {
  const [state] = useListAddress(one.currentPath, one.go);
  const { rows, total, perPage } = useRuns(state, one.id);
  const at = rows.findIndex((r) => r.id === run);
  const goTo = (r: ListedRun | undefined) => r && (() => one.go(toRun(one.id, r.id, one.base) + searchOf(one.currentPath), { replace: true }));
  const before = at < 0 ? undefined : rows.slice(at + 1).find((r) => r.started_at && r.result !== "skipped")?.id;
  return {
    place: at < 0 ? undefined : `${sayCount((state.page - 1) * (perPage ?? 0) + at + 1)} of ${sayCount(total)}`,
    newer: at > 0 ? goTo(rows[at - 1]) : undefined,
    older: at >= 0 ? goTo(rows[at + 1]) : undefined,
    before,
  };
}

function Way({ one, run, near }: Props & { near: ReturnType<typeof useNeighbours> }) {
  const list = toAutomation(one.id, "runs", one.base) + searchOf(one.currentPath);
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Button type="button" variant="ghost" onClick={() => one.go(list)}><ArrowLeft aria-hidden />All runs</Button>
      <div className="flex flex-wrap items-center gap-1">
        {near.place && <span className="mr-1 text-muted-foreground">{near.place}</span>}
        <IconButton label="Newer run" disabled={!near.newer} onClick={near.newer}><ChevronUp aria-hidden /></IconButton>
        <IconButton label="Older run" disabled={!near.older} onClick={near.older}><ChevronDown aria-hidden /></IconButton>
        <Button type="button" variant="outline" onClick={() => copyLink(linkTo(toRun(one.id, run, one.base)))}><Link aria-hidden />Copy the link</Button>
      </div>
    </div>
  );
}

function Top({ one, listed, onAgain }: { one: One; listed: ListedRun; onAgain: () => void }) {
  const took = sayTook(listed);
  const done = listed.result === "done" && listed.can_change;
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 className="text-lg font-semibold"><Status word={sayResult(listed)} tone={isQuiet(listed) ? "off" : RESULT[listed.result].tone} className="text-lg" /></h2>
        <p className="text-muted-foreground">{sayMomentInFull(new Date(listed.started_at ?? listed.created_at))}{took && (took.endsWith("so far") ? `. ${took}` : `. It took ${took}`)}</p>
      </div>
      {done && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={onAgain}><Play aria-hidden />Run again…</Button>
          <Button type="button" variant="outline" onClick={() => one.go(`${toAutomation(one.id, undefined, one.base)}?run=${encodeURIComponent(listed.id)}`)}><Workflow aria-hidden />Show it on the steps</Button>
        </div>
      )}
    </div>
  );
}

const goesOn = (run: RunDetail) => run.status === "running" || run.status === "pending";
const pretty = (value: unknown) => (typeof value === "string" ? value : JSON.stringify(value, null, 2));

const Returned = ({ run: { result } }: { run: RunDetail }) => (result === undefined || result === null ? null : <CodeBlock title="Result" language="Value returned by the code" text={pretty(result)} />);

function Printed({ run }: { run: RunDetail }) {
  if (!run.log && (goesOn(run) || !run.started_at)) return null;
  return <CodeBlock title="Printed text" language={run.log_truncated ? "Only the first part of the printed text is kept" : undefined} text={run.log ?? ""} none="It printed nothing." />;
}

function Kept({ more }: { more?: RunMore }) {
  return more?.kept_until ? <p className="text-xs text-muted-foreground">This run is deleted on {sayDate(new Date(more.kept_until))}. The files that it wrote are kept.</p> : null;
}

const Withheld = ({ one: { row, nameOf } }: { one: One }) => (
  <Note title="You can see the result of this run, but not its values, printed text and files">These are visible to {row.owner ? `the owner, ${inText(nameOf(row.owner))}, ` : ""}administrators and the person who started it.</Note>
);

/** What it wrote, sent, handed back and printed. */
function Made({ run, one: { id, go }, more }: { run: RunDetail; one: One; more?: RunMore }) {
  return (
    <>
      <Files outputs={run.outputs ?? []} gone={more?.gone_files ?? []} status={run.status} go={go} />
      <Returned run={run} />
      <Messages automation={id} run={run.id} status={run.status} go={go} />
      <Printed run={run} />
      <RecordingLeavesOutArguments connections={run.arguments_not_kept_on} />
    </>
  );
}

function Whole({ run, one, near }: { run: RunDetail; one: One; near: ReturnType<typeof useNeighbours> }) {
  const { id, base, go, admin } = one;
  const [overlap, setOverlap] = useState(false);
  const more = useRunMore(id, run.id, run.status).data;
  const listed = asListed(run, more?.failure, one);
  const doing = useRunDoing({ base, onNavigate: go });
  return (
    <>
      <Top one={one} listed={listed} onAgain={() => doing.again(listed)} />
      <Meaning one={one} run={run} listed={listed} more={more} before={near.before} doing={{ again: () => doing.again(listed), stop: () => doing.stop([listed]), look: () => doing.look([listed]), overlap: () => setOverlap(true) }} />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="grid min-w-0 gap-3">
          <Approval run={run} one={one} />
          {run.withheld ? <Withheld one={one} /> : <Made run={run} one={one} more={more} />}
          <Attempts run={run} admin={admin} />
        </div>
        <div className="grid min-w-0 gap-3">
          <Details run={run} one={one} />
          {!run.withheld && <><GivenValues run={run} params={one.full.contract.params ?? []} /><Memory run={run} /></>}
        </div>
      </div>
      <Kept more={more} />
      {overlap && <OverlapSheet one={one} onClose={() => setOverlap(false)} />}
      {doing.over}
    </>
  );
}

/** One run: what became of it, what to do, and what it wrote (#3417). */
export function RunPart({ one, run: id }: Props) {
  const { data: run, error, refetch } = useRun(one.id, id);
  const near = useNeighbours({ one, run: id });
  const missing = (error as { status?: number } | null)?.status === NONE;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Way one={one} run={id} near={near} />
      {run && !missing ? <Whole key={id} run={run} one={one} near={near} /> : missing ? (
        <Say icon={SearchX} title="This run no longer exists" actions={<Button type="button" onClick={() => one.open("runs")}>All runs</Button>}>Runs are deleted after some time. The files that they wrote are kept.</Say>
      ) : error ? <NotLoaded what="The run" still="The run itself is not affected." onRetry={() => void refetch()} /> : <Loading label="Loading the run" />}
    </div>
  );
}
