import { useEffect, useRef, useState } from "react";

import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import { MINE, useTimelineTable, type TimelineAsked, type TimelinePlanned, type TimelineTable } from "@/api/portal/hooks/projectTimeline";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { TimeTable, TimeTableKey, type TimeColumn } from "@/components/ui/time-table";
import { plural, sayHour, sayMonth } from "@/lib/values";
import type { Navigate } from "../words";
import { PlannedKey, PlannedRows } from "./Planned";
import { kindsOf, plainSum, sayDay, saySpan, type ChosenCell } from "./timeWords";

const NAMES = { phone: 88, wide: 128 };
/** Where something is planned, whose names are longer. */
const PLANNED = { phone: 112, wide: 256 };
const ONE = { phone: 44, wide: 28 };
const MOST = 90;

/** How many columns of a table fit, and how many stand under one date. */
function useRoom(phone: boolean, planned: boolean) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const read = () => setWidth(Math.round(el.clientWidth / 20) * 20);
    read();
    if (typeof ResizeObserver === "undefined") return;
    const watch = new ResizeObserver(read);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  const side = phone ? "phone" : "wide";
  // A window without a layout still gets a table.
  const room = (width || 1000) - (planned ? PLANNED : NAMES)[side];
  return { box, columns: Math.max(3, Math.min(MOST, Math.floor(room / ONE[side]))), room };
}

const LABEL = 62;

/** What stands over a column that starts then. */
function labelOf(step: string, at: Date): string {
  if (/m$|h$/.test(step)) return sayHour(at).replace(":00", "");
  if (step.endsWith("y")) return String(at.getFullYear());
  if (step.endsWith("mo")) return sayMonth(at);
  return dayAlone(at);
}

const FINEST = "15m";
const inDay = (step: string) => /\dm$|h$/.test(step);
const dayAlone = (at: Date) => sayDay(at).replace(/, \d{4}$/, "");

/** Planned work and dates, or nothing where there are none. */
const someOf = (planned?: TimelinePlanned) => (planned && planned.lines.length + planned.dates.length > 0 ? planned : undefined);
const WORDS = { mine: { one: "notification", below: "Notifications" }, project: { one: "change", below: "Activity" } };

export function TimeDrawing({ project, asked, planned, cell, phone, onCell, onCloser, onDate, onNavigate }: { project: string; asked: TimelineAsked; planned?: TimelinePlanned; cell: ChosenCell | null; phone: boolean; onCell: (cell: ChosenCell | null) => void; onCloser: (from: Date, to: Date) => void; onDate?: (date: ProjectDate) => void; onNavigate: Navigate }) {
  const plans = someOf(planned);
  const own = project === MINE;
  const words = WORDS[own ? "mine" : "project"];
  const { box, columns, room } = useRoom(phone, Boolean(plans));
  const table = useTimelineTable(project, asked, columns, true);
  return (
    <Card className="gap-2.5 px-3.5 py-3">
      <div ref={box}>
        {table.data
          ? <Drawn kinds={kindsOf(project)} one={words.one} table={table.data} room={room} cell={cell} onCell={onCell} onCloser={onCloser} above={plans && <PlannedRows planned={plans} project={project} cuts={table.data.cuts} onDate={onDate} onNavigate={onNavigate} below={words.below} />} />
          : table.isError ? <NotLoaded small what="The chart" still="The list below is complete." onRetry={() => void table.refetch()} /> : <LoadingRows rows={7} />}
      </div>
      {plans && <PlannedKey />}
      {table.data && !own && <Key finest={table.data.step === FINEST} />}
    </Card>
  );
}

const Key = ({ finest }: { finest: boolean }) => (
  <TimeTableKey><span className="flex items-center gap-1.5"><span aria-hidden className="h-5 w-6 rounded-sm bg-selected" />today</span>{!finest && <span>Select a date to zoom in.</span>}</TimeTableKey>
);

function Drawn({ kinds, one, table: { cuts, step, rows }, room, cell, above, onCell, onCloser }: { kinds: ReturnType<typeof kindsOf>; /** What is counted: "change". */ one: string; above?: React.ReactNode; table: TimelineTable; room: number; cell: ChosenCell | null; onCell: (cell: ChosenCell | null) => void; onCloser: (from: Date, to: Date) => void }) {
  const starts = cuts.map((c) => new Date(c));
  const now = new Date();
  const columns = starts.slice(0, -1).map((from, i): TimeColumn => ({ id: cuts[i]!, label: labelOf(step, from), says: saySpan(from, starts[i + 1]!), now: from <= now && now < starts[i + 1]!, day: inDay(step) ? dayAlone(from) : undefined }));
  const every = Math.max(1, Math.ceil(LABEL / (room / Math.max(1, columns.length))));
  const known = kinds.flatMap((k) => {
    const row = rows.find((r) => r.kind === k.id);
    return row ? [{ ...k, places: row.cells.map((c) => ({ column: c.column, changes: c.changes, runs: c.runs, failed: c.failed, rolledBack: c.rolled_back, says: `${k.label}, ${columns[c.column]?.says ?? ""}: ${plainSum(c, one)}${c.rolled_back ? `, ${plural(c.rolled_back, "time")} rolled back` : ""}` })) }] : [];
  });
  const at = cell ? cuts.findIndex((c) => Date.parse(c) === Date.parse(cell.from)) : -1;
  const choose = (kind: string, i: number) => onCell(cell?.kind === kind && at === i ? null : { kind, from: starts[i]!.toISOString(), to: starts[i + 1]!.toISOString() });
  return (
    <TimeTable
      caption="Changes by type and time. Use the arrow keys to move and Enter to list the changes."
      columns={columns}
      rows={known}
      every={every}
      chosen={cell && at >= 0 ? { row: cell.kind, column: at } : null}
      onChoose={choose}
      above={above}
      onCloser={step === FINEST ? undefined : (i) => onCloser(starts[i]!, starts[i + 1]!)}
    />
  );
}
