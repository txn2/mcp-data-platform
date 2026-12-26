import { useState } from "react";
import { History, Play, RefreshCw } from "lucide-react";

import { useRunMore } from "@/api/automations/run";
import { isOpen, useRuns, type RunFigures } from "@/api/automations/runs";
import type { ListedRun } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { StatusMark } from "@/components/ui/status";
import { useListAddress } from "@/lib/useListAddress";
import { plural, sayCount, sayDateAndHour, sayDuration } from "@/lib/values";
import { Quiet, TwoLines } from "../parts/cells";
import { usePeople } from "../parts/useYou";
import { linkTo, toRun } from "../routes";
import { resultFilter, runActions, startedByFilter } from "../runs/rowOf";
import { hasFailed, isQuiet, RESULT, sayResult, sayTook, sayWhy } from "../runs/runWords";
import { useRunDoing } from "../runs/useRunDoing";
import type { One } from "../page/useOne";
import { inText, STARTED_BY } from "../words";
import { OverlapCard, OverlapSheet } from "./OverlapCard";

const began = (r: ListedRun) => sayDateAndHour(new Date(r.started_at ?? r.created_at));
const wrote = (r: ListedRun) => (r.files ? plural(r.files, "file") : "Nothing");

function columnsOf(can: boolean, rows: ListedRun[]): ListColumn<ListedRun>[] {
  return [
    { id: "result", label: "Result", text: (r) => [sayResult(r), sayWhy(r)].filter(Boolean).join(": "), cell: (r) => <TwoLines first={sayResult(r)} second={sayWhy(r)} tone={RESULT[r.result].tone} quiet={isQuiet(r)} />, width: 320 },
    ...(rows.some((r) => r.environment) ? [{ id: "environment", label: "Environment", text: (r: ListedRun) => r.environment ?? "", width: 120 }] : []),
    { id: "took", label: "Took", text: (r) => sayTook(r) || "Did not start", cell: (r) => sayTook(r) || <Quiet>–<span className="sr-only">Did not start</span></Quiet>, width: 130, order: "amount", number: true },
    { id: "started_by", label: "Started by", text: (r) => STARTED_BY[r.started_by], width: 124 },
    ...(can ? [{ id: "files", label: "Wrote", text: wrote, cell: (r: ListedRun) => (r.files ? wrote(r) : <Quiet>Nothing</Quiet>), width: 100, order: "amount" as const, number: true }] : []),
    { id: "version", label: "Version", text: (r) => sayCount(r.version), width: 90, order: "amount", number: true },
  ];
}

/** "44 of 48 worked, 4 failed. Usually it takes 41 seconds." */
function Figures({ of }: { of?: RunFigures }) {
  if (!of?.runs) return null;
  return (
    <p className="flex flex-wrap gap-x-5 gap-y-1">
      <span><b>{sayCount(of.worked ?? 0)} of {sayCount(of.runs)}</b> worked{of.failed ? `, ${sayCount(of.failed)} failed` : ""}</span>
      {of.usual_ms ? <span>Usually it takes <b>{sayDuration(of.usual_ms)}</b></span> : null}
    </p>
  );
}

function emptyOf({ can, writes, ask, open, row }: One) {
  if (!can) return "Its runs appear here.";
  if (row.starts.length > 0) return <>It runs for the first time when something starts it. You can also run it now.<Run ask={ask} /></>;
  if (!writes) return <>Run it now to see what it does.<Run ask={ask} /></>;
  return (
    <>
      Run it now, or add something that starts it, such as a schedule.
      <Run ask={ask}><Button type="button" variant="link" onClick={() => open("handlers")}>Add a schedule in Handlers</Button></Run>
    </>
  );
}

const Run = ({ ask, children }: { ask: One["ask"]; children?: React.ReactNode }) => (
  <span className="mt-2 flex flex-wrap justify-center gap-2"><Button type="button" variant="outline" onClick={() => ask("run")}><Play aria-hidden />Run…</Button>{children}</span>
);

/** How long runs are kept, which any of them can say. */
export function Kept({ automation, run }: { automation?: string; run?: Pick<ListedRun, "id" | "result"> }) {
  const days = useRunMore(automation ?? "", run?.id ?? "", automation && run?.result).data?.kept_days;
  return days ? <p className="text-xs text-muted-foreground">A run is deleted after {plural(days, "day")}. The files that it wrote stay.</p> : null;
}

/** The runs of one automation, and what happens when two would be at work together (#3416). */
export function RunsPart({ one }: { one: One }) {
  const { id, base, can, currentPath, go } = one;
  const [state, onState] = useListAddress(currentPath, go);
  const [changing, setChanging] = useState(false);
  const list = useRuns(state, id);
  const { query } = list;
  const nameOf = usePeople(list.rows.map((r) => r.looked_by));
  const search = /\?[^#]*/.exec(currentPath)?.[0] ?? "";
  const doing = useRunDoing({ base, onNavigate: go });
  const rowOf = (r: ListedRun): ListRow => {
    const to = toRun(id, r.id, base) + search;
    const loud = hasFailed(r) && !isQuiet(r);
    return {
      id: r.id,
      name: began(r),
      href: linkTo(to),
      onOpen: () => go(to),
      line: [
        <span key="result" className={loud ? "text-destructive" : undefined}><StatusMark tone={RESULT[r.result].tone} className="mr-1.5" />{sayResult(r)}</span>,
        r.environment,
        sayTook(r),
        r.looked_by && `Looked at by ${inText(nameOf(r.looked_by))}`,
        sayWhy(r),
      ].filter(Boolean),
      actions: [runActions(r, { go, stop: doing.stop, look: doing.look, again: doing.again })].filter((g) => g.length > 0),
    };
  };
  return (
    <>
      <ListPage
        {...list}
        within
        title="Runs"
        nouns={["run", "runs"]}
        icon={History}
        state={state}
        onState={onState}
        startSort={{ key: "started", dir: "desc" }}
        nameLabel="Started"
        nameSorts={false}
        columns={columnsOf(can, list.rows)}
        rowOf={rowOf}
        wraps
        searchLabel="Search runs"
        filters={[resultFilter(list.choices), { id: "when", label: "Started", kind: "days", options: list.choices("when") }, startedByFilter(list.choices)]}
        tools={<Button type="button" variant="outline" busy={query.isRefetching && !list.rows.some((r) => isOpen(r.result)) && "Reading…"} onClick={() => void query.refetch()}><RefreshCw aria-hidden />Refresh</Button>}
        notes={<Figures of={query.data?.figures} />}
        emptyTitle="It has not run yet"
        empty={emptyOf(one)}
      />
      <Kept automation={id} run={list.rows[0]} />
      {can && <OverlapCard one={one} onChange={() => setChanging(true)} />}
      {changing && <OverlapSheet one={one} onClose={() => setChanging(false)} />}
      {doing.over}
    </>
  );
}
