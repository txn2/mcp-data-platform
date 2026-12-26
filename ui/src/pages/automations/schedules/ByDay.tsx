import { Fragment, useState } from "react";

import type { Mark, TimelineRow } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { Status } from "@/components/ui/status";
import { dayNumber } from "@/lib/scheduleCron";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import { capital, dayText, nearDay, timeOf, type Here } from "@/lib/scheduleWords";
import { compareNames } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { inText, saySchedule, titleOf } from "../words";
import { ScheduleDetail, type ScheduleDoing } from "./ScheduleDetail";
import { MARK, sayCounts, sayOdd } from "./spans";

const FIRST = 50;
const MORE = 100;

type Entry = Mark & { row: TimelineRow; ms: number };

const entriesOf = (rows: TimelineRow[]): Entry[] =>
  rows
    .filter((r) => !r.band)
    .flatMap((row) => row.marks.map((m) => ({ ...m, row, ms: new Date(m.at).getTime() })))
    .sort((a, b) => a.ms - b.ms || compareNames(titleOf(a.row.schedule.automation), titleOf(b.row.schedule.automation)));

function Name({ row, onOpen }: { row: TimelineRow; onOpen: (row: TimelineRow) => void }) {
  return <Button type="button" variant="link" wrap aria-haspopup="dialog" className="min-h-control justify-start px-0 text-left font-medium text-foreground no-underline" onClick={() => onOpen(row)}>{titleOf(row.schedule.automation)}</Button>;
}

const Now = ({ here }: { here: Here }) => <li className="border-t-2 border-t-primary py-1 text-xs text-link">Now, {timeOf(here.now, here.zone)}</li>;

interface Props {
  rows: TimelineRow[];
  span: TimelineSpan;
  here: Here;
  caption: string;
  doing: ScheduleDoing;
}

function Often({ rows, span, here, onOpen }: Pick<Props, "rows" | "span" | "here"> & { onOpen: (row: TimelineRow) => void }) {
  const often = rows.filter((r) => r.band);
  if (often.length === 0) return null;
  return (
    <>
      <h3 className="mt-3 font-semibold">{span.days === 1 ? "Many times a day" : "Too many runs to list"}</h3>
      <ul>
        {often.map((r) => (
          <li key={r.schedule.id} className="grid grid-cols-[minmax(0,1fr)] justify-items-start border-t py-1.5 text-xs text-muted-foreground">
            <Name row={r} onOpen={onOpen} />
            <span>{saySchedule(r.schedule)}</span>
            <span>{sayCounts(r.counts)}. {sayOdd(r, span, here)}</span>
          </li>
        ))}
      </ul>
    </>
  );
}

function One({ entry: e, here, onOpen }: { entry: Entry; here: Here; onOpen: (row: TimelineRow) => void }) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 border-t py-1.5">
      <span className="col-span-2 tabular-nums">{timeOf(e.ms, here.zone)}</span>
      <span className={cn("min-w-0", e.what === "paused" && "opacity-80")}><Name row={e.row} onOpen={onOpen} /></span>
      <Status word={MARK[e.what].word} tone={MARK[e.what].tone} />
    </li>
  );
}

const DayHead = ({ at, here }: { at: number; here: Here }) => <li className="pt-3.5 pb-1.5"><h3 className="font-semibold">{[capital(nearDay(at, here.zone, here)), dayText(dayNumber(at, here.zone), here)].filter(Boolean).join(", ")}</h3></li>;

/** Where the line for now stands: before this entry, after all of them, or nowhere. */
function placeOfNow(entries: Entry[], shown: number, span: TimelineSpan, here: Here): number {
  if (here.now < span.from || here.now >= span.to || entries.length === 0) return -1;
  const next = entries.findIndex((e) => e.ms > here.now);
  return next < 0 ? entries.length : Math.min(next, shown + 1);
}

function Entries({ entries, limit, span, here, onOpen }: { entries: Entry[]; limit: number; onOpen: (row: TimelineRow) => void } & Pick<Props, "span" | "here">) {
  const shown = entries.slice(0, limit);
  const now = placeOfNow(entries, shown.length, span, here);
  const dayAt = (i: number) => (shown[i] ? dayNumber(shown[i].ms, here.zone) : undefined);
  return (
    <ul>
      {shown.map((e, i) => (
        <Fragment key={`${e.row.schedule.id}:${e.at}`}>
          {span.days > 1 && dayAt(i) !== dayAt(i - 1) && <DayHead at={e.ms} here={here} />}
          {i === now && <Now here={here} />}
          <One entry={e} here={here} onOpen={onOpen} />
        </Fragment>
      ))}
      {now === shown.length && <Now here={here} />}
    </ul>
  );
}

/** The same runs on a phone: one after the other, in words. */
export function ByDay({ rows, span, here, caption, doing }: Props) {
  const [limit, setLimit] = useState(FIRST);
  const [open, setOpen] = useState<TimelineRow | null>(null);
  const entries = entriesOf(rows);
  const automation = open?.schedule.automation;
  return (
    <>
      <Entries entries={entries} limit={limit} span={span} here={here} onOpen={setOpen} />
      {entries.length > limit && <Button type="button" variant="link" className="px-0" onClick={() => setLimit(limit + MORE)}>Show more runs ({sayCount(entries.length - limit)} left)</Button>}
      <Often rows={rows} span={span} here={here} onOpen={setOpen} />
      {open && automation && (
        <Sheet
          open
          onClose={() => setOpen(null)}
          dirty={false}
          title={titleOf(automation)}
          about={`By ${inText(doing.nameOf(automation.owner))}`}
          footer={<Button type="button" variant="outline" onClick={() => setOpen(null)}>Close</Button>}
        >
          <ScheduleDetail row={rows.find((r) => r.schedule.id === open.schedule.id) ?? open} span={span} caption={caption} here={here} doing={doing} />
        </Sheet>
      )}
    </>
  );
}
