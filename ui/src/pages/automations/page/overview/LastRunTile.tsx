import type { ReactNode } from "react";
import { CircleDashed } from "lucide-react";

import type { Overview } from "@/api/automations/one";
import type { Failure, LastRun } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import type { Tone } from "@/lib/status";
import { sayDuration, sayWhen } from "@/lib/values";
import { sayFailure } from "../../list/listWords";
import { ToLine } from "../../parts/ToLine";
import { toRun } from "../../routes";
import { asksValues, cannotStart } from "../standing";
import type { One } from "../useOne";
import { Tile } from "./Tile";

const past = (at: string | undefined) => (at ? sayWhen(new Date(at)) : "");
const lasted = (r: LastRun) => (r.finished_at && r.started_at ? new Date(r.finished_at).getTime() - new Date(r.started_at).getTime() : undefined);

interface Props {
  one: One;
  overview?: Overview;
}

function Why({ one, failure }: { one: One; failure?: Failure }) {
  if (!failure) return null;
  return (
    <>
      <p className="line-clamp-3">{sayFailure(failure)}</p>
      {failure.line !== undefined && <ToLine one={one} line={failure.line} />}
    </>
  );
}

const inRow = ({ failed_in_row: n, last_worked_at: at }: Overview) => (n > 1 ? `It failed ${n} times in a row. ${at ? `It last worked ${past(at)}.` : "It has not worked yet."}` : undefined);

function usual(overview: Overview | undefined) {
  return overview?.usual_ms ? <p>It usually takes {sayDuration(overview.usual_ms)}.</p> : undefined;
}

interface Said {
  says: string;
  tone: Tone;
  text?: ReactNode;
  open: string;
  again?: boolean;
  stop?: boolean;
}

/** What goes on now. */
function going({ one: { row }, overview }: Props, run: LastRun): Said | undefined {
  const since = sayDuration(Date.now() - new Date(run.started_at ?? run.created_at).getTime());
  switch (row.state) {
    case "running":
      return run.started_at ? { says: `Running for ${since}`, tone: "go", text: usual(overview), open: "Follow the run", stop: true } : { says: "Waiting to start", tone: "wait", text: "It starts when another run has finished.", open: "Follow the run", stop: true };
    case "waiting":
      return { says: "Waiting for approval", tone: "warn", text: `A person must approve its changes. It has waited for ${since}.`, open: "Show the changes" };
    case "not_responding":
      return { says: "Not responding", tone: "warn", text: "It continues or ends automatically within a few minutes.", open: "Open the run" };
    default:
      return undefined;
  }
}

/** How the last one ended. */
function ended({ one, overview }: Props, run: LastRun): Said {
  const at = past(run.finished_at ?? run.started_at ?? run.created_at);
  if (run.status === "failed" || run.failure) return { says: `Failed ${at}`, tone: "bad", text: <><Why one={one} failure={run.failure} />{overview && <p>{inRow(overview)}</p>}</>, open: "Open the failed run", again: true };
  const took = lasted(run);
  if (run.status === "succeeded") return { says: `Done ${at}`, tone: "ok", text: took !== undefined && `It took ${sayDuration(took)}.`, open: "Open the run" };
  return { says: `Stopped ${at}`, tone: "off", text: "Data that it had already written is kept.", open: "Open the run", again: true };
}

function Buttons({ one, said }: { one: One; said: Said }) {
  const { row, can, base, go, ask, open } = one;
  if (!can) return <Button type="button" variant="outline" onClick={() => open("runs")}>Show the runs</Button>;
  return (
    <>
      <Button type="button" variant="outline" onClick={() => go(toRun(row.id, row.last_run!.id, base))}>{said.open}</Button>
      {said.again && !cannotStart(row) && <Button type="button" variant="outline" onClick={() => ask("again")}>{asksValues(one) ? "Run again…" : "Run again"}</Button>}
      {said.stop && <Button type="button" variant="outline" onClick={() => ask("stop")}>Stop…</Button>}
    </>
  );
}

const never = (starts: boolean, can: boolean) => (starts ? "It runs for the first time when something starts it." : can && "Run it to see if it works.");

/** Whether it works: how the last run ended, or what the current version does. */
export function LastRunTile(props: Props) {
  const { row, can } = props.one;
  const run = row.last_run;
  if (!run) return <Tile title="Last run" icon={CircleDashed} says="It has not run yet">{never(row.starts.length > 0, can)}</Tile>;
  const now = going(props, run);
  const said = now ?? ended(props, run);
  return <Tile title={now ? "Now" : "Last run"} says={said.says} tone={said.tone} buttons={<Buttons one={props.one} said={said} />}>{said.text}</Tile>;
}
