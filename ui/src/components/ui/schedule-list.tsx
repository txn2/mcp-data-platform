import * as React from "react";

import { dayNumber } from "@/lib/scheduleCron";
import { countText, RUN_WORDS, troubleText, type TimelineRun } from "@/lib/scheduleTimeline";
import { dayText, timeOf, type Here } from "@/lib/scheduleWords";
import { compareNames } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import { wordsOf, type LanesProps, type TimelineSchedule } from "./schedule-drawing";
import { Status } from "./status";

type Entry = TimelineRun & { schedule: TimelineSchedule };

/** Every single run of the lanes, by time and then by name. */
export const entriesOf = (lanes: LanesProps["lanes"]): Entry[] =>
  lanes
    .filter((l) => !l.allDay)
    .flatMap((l) => l.runs.map((r) => ({ ...r, schedule: l.schedule })))
    .sort((a, b) => a.at - b.at || compareNames(a.schedule.name, b.schedule.name));

function Name({ schedule, focus, off, onOpen }: { schedule: TimelineSchedule; focus?: string; off?: boolean; onOpen: (id: string) => void }) {
  return (
    <button
      type="button"
      data-focus={focus}
      className={cn("cursor-pointer rounded-sm text-left font-medium break-words outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11", off && "text-muted-foreground")}
      onClick={() => onOpen(schedule.id)}
    >
      {schedule.name}
    </button>
  );
}

function Now({ here }: { here: Here }) {
  return <li className="border-t-2 border-t-primary py-1 text-xs text-link">Now, {timeOf(here.now, here.zone)}</li>;
}

function Entry({ entry, here, focus, onOpen }: { entry: Entry; here: Here; focus: string; onOpen: (id: string) => void }) {
  const { word, tone } = RUN_WORDS[entry.state];
  return (
    <li className="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-t py-1.5">
      <span className="w-full shrink-0 tabular-nums md:w-19">{timeOf(entry.at, here.zone)}</span>
      <span className="min-w-0 flex-1"><Name schedule={entry.schedule} focus={focus} off={entry.state === "off"} onOpen={onOpen} /></span>
      <Status word={word} tone={tone} />
    </li>
  );
}

/** The same runs as the drawing, one after the other, in words. */
export function ScheduleList({ lanes, span, here, limit, onOpen }: LanesProps & { limit: number; onOpen: (id: string) => void }) {
  const entries = entriesOf(lanes);
  const shown = entries.slice(0, limit);
  const often = lanes.filter((l) => l.allDay);
  const holdsNow = here.now >= span.from && here.now < span.to;
  const next = shown.findIndex((e) => e.at > here.now);
  const allPast = holdsNow && next < 0 && shown.length === entries.length && shown.length > 0;
  return (
    <>
      {often.length > 0 && (
        <>
          <h4 className="font-semibold">All day</h4>
          <ul>
            {often.map((l) => (
              <li key={l.schedule.id} className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-0.5 border-t py-2">
                <Name schedule={l.schedule} onOpen={onOpen} />
                <span className="text-xs text-muted-foreground">{wordsOf(l.schedule.cron)}</span>
                <span className="text-xs text-muted-foreground">{countText(l.runs)}. {troubleText(l.runs, span, here)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
      <ul>
        {shown.map((e, i) => {
          const day = dayNumber(e.at, here.zone);
          const newDay = span.days > 1 && (i === 0 || dayNumber(shown[i - 1]!.at, here.zone) !== day);
          return (
            <React.Fragment key={`${e.schedule.id}:${e.at}`}>
              {holdsNow && i === next && <Now here={here} />}
              {newDay && <li className="pt-3.5 pb-1.5"><h4 className="font-semibold">{dayText(day, here)}</h4></li>}
              <Entry entry={e} here={here} focus={`run-${i}`} onOpen={onOpen} />
            </React.Fragment>
          );
        })}
        {allPast && <Now here={here} />}
      </ul>
    </>
  );
}
