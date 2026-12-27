import { Fragment, useState } from "react";

import type { Span, TimelineRow } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { Status } from "@/components/ui/status";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import { timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { inText, titleOf } from "../words";
import { PartHead, type Folds } from "./PartHead";
import { ScheduleDetail, type ScheduleDoing } from "./ScheduleDetail";
import { captionOf, MARK, PARTS, sayOdd, sayRhythm, whenIn, type Drawn, type Part, type Run } from "./spans";

// The timeline on a phone: the same parts, in words (#3646).

const FIRST = 50;
const MORE = 100;

type Entry = Run & { row: TimelineRow };

const ROW = "h-auto min-h-11 w-full justify-stretch rounded-none px-0 py-2.5 text-left font-normal";
const TIME: Record<Span, string> = {
  day: "grid-cols-[76px_minmax(0,1fr)_auto]",
  week: "grid-cols-[112px_minmax(0,1fr)_auto]",
  quarter: "grid-cols-[128px_minmax(0,1fr)_auto]",
};

interface Shared {
  by: Span;
  span: TimelineSpan;
  here: Here;
  onOpen: (row: TimelineRow) => void;
}

const Now = ({ here }: { here: Here }) => <li className="border-t-2 border-t-primary py-1 text-xs text-link">Now, {timeOf(here.now, here.zone)}</li>;

/** Every run by its time, up to `limit`. */
function ByTime({ entries, limit, by, span, here, onOpen }: Shared & { entries: Entry[]; limit: number }) {
  const next = entries.findIndex((e) => e.at > here.now);
  const holdsNow = here.now >= span.from && here.now < span.to;
  const now = next < 0 ? entries.length : next;
  const shown = entries.slice(0, limit);
  return (
    <ul>
      {shown.map((e, i) => (
        <Fragment key={`${e.row.schedule.id}:${e.at}`}>
          {holdsNow && i === now && <Now here={here} />}
          <li className="border-t">
            <Button type="button" variant="ghost" wrap aria-haspopup="dialog" className={cn(ROW, "grid items-baseline gap-2", TIME[by])} onClick={() => onOpen(e.row)}>
              <span className="whitespace-nowrap text-muted-foreground tabular-nums">{whenIn(span, e.at, here)}</span>
              <b className="min-w-0 font-medium wrap-anywhere">{titleOf(e.row.schedule.automation)}</b>
              <Status word={MARK[e.what].word} tone={MARK[e.what].tone} className="text-xs" />
            </Button>
          </li>
        </Fragment>
      ))}
      {holdsNow && now === shown.length && <Now here={here} />}
    </ul>
  );
}

/** What runs too often for a line of each run. */
function ByName({ rows, span, here, onOpen }: Omit<Shared, "by"> & { rows: Drawn[] }) {
  return (
    <ul>
      {rows.map(({ row }) => {
        const odd = sayOdd(row, span, here);
        return (
          <li key={row.schedule.id} className="border-t">
            <Button type="button" variant="ghost" wrap aria-haspopup="dialog" className={cn(ROW, "grid grid-cols-[minmax(0,1fr)] gap-0.5")} onClick={() => onOpen(row)}>
              <b className="font-medium wrap-anywhere">{titleOf(row.schedule.automation)}</b>
              <span className="text-xs text-muted-foreground">{sayRhythm(row)}</span>
              {odd && <span className={cn("text-xs", row.counts.failed ? "text-destructive" : "text-warn")}>{odd}</span>}
            </Button>
          </li>
        );
      })}
    </ul>
  );
}

function PartInWords({ part, folds, ...of }: Shared & { part: Part; folds: Folds }) {
  const [limit, setLimit] = useState(FIRST);
  // One at set times with more runs than were sent is listed by its name.
  const timed = part.id === "set" ? part.rows.filter((d) => d.bars.length === 0) : [];
  const named = part.rows.filter((d) => !timed.includes(d));
  const entries = timed.flatMap((d) => d.runs.map((r): Entry => ({ ...r, row: d.row }))).sort((a, b) => a.at - b.at);
  const more = entries.length - limit;
  return (
    <section aria-label={PARTS[part.id]}>
      <PartHead part={part} folds={folds} />
      {!folds.has(part.id) && (
        <>
          {entries.length > 0 && <ByTime entries={entries} limit={limit} {...of} />}
          {more > 0 && <Button type="button" variant="link" className="px-0" onClick={() => setLimit(limit + MORE)}>Show more runs ({sayCount(more)} left)</Button>}
          {named.length > 0 && <ByName rows={named} {...of} />}
        </>
      )}
    </section>
  );
}

export function InWords({ parts, by, span, here, doing, folds }: { parts: Part[]; by: Span; span: TimelineSpan; here: Here; doing: ScheduleDoing; folds: Folds }) {
  const [open, setOpen] = useState<TimelineRow | null>(null);
  const automation = open?.schedule.automation;
  const now = parts.flatMap((p) => p.rows).find((d) => d.row.schedule.id === open?.schedule.id)?.row ?? open;
  return (
    <div>
      {parts.map((p) => <PartInWords key={p.id} part={p} folds={folds} by={by} span={span} here={here} onOpen={setOpen} />)}
      {now && automation && (
        <Sheet
          open
          onClose={() => setOpen(null)}
          dirty={false}
          title={titleOf(automation)}
          about={`By ${inText(doing.nameOf(automation.owner))}`}
          footer={<Button type="button" variant="outline" onClick={() => setOpen(null)}>Close</Button>}
        >
          <ScheduleDetail row={now} span={span} caption={captionOf(span, here)} here={here} doing={doing} />
        </Sheet>
      )}
    </div>
  );
}
