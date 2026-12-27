import { Clock, X } from "lucide-react";

import type { Span, TimelineMore } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import { dayNumber } from "@/lib/scheduleCron";
import { dayText, timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";

export type Busy = NonNullable<TimelineMore["busy"]>;

/** "at 10:00 PM", and for more than a day "on Monday, Dec 21 at 10:00 PM". */
export function sayBusyAt(busy: Busy, by: Span, here: Here): string {
  const at = new Date(busy.at).getTime();
  const time = `at ${timeOf(at, here.zone)}`;
  return by === "day" ? time : `on ${dayText(dayNumber(at, here.zone), here)} ${time}`;
}

const sayOthers = (n: number, start: string) => (n === 1 ? ` 1 more also ${start} then, because it runs every few minutes or hours. It is not shown.` : ` ${sayCount(n)} more also ${start} then, because they run every few minutes or hours. They are not shown.`);

/** The minute at which the most automations with a set time start, to spread them or to look at them (#3645). */
export function BusyNote({ busy, only, onOnly, by, here }: { busy: Busy; only: boolean; onOnly: (on: boolean) => void; by: Span; here: Here }) {
  const at = sayBusyAt(busy, by, here);
  const n = sayCount(busy.automations);
  const { others = 0 } = busy;
  const start = new Date(busy.at).getTime() > here.now ? "start" : "started";
  return (
    <div role="status" className={cn("flex flex-wrap items-center gap-x-2 gap-y-1.5", only && "rounded-md bg-selected px-3 py-2")}>
      <Clock aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <p className="min-w-0 flex-1 md:flex-initial">
        {only ? <><b>Only the {n} automations that {start} {at}.</b>{others > 0 && sayOthers(others, start)}</> : `${n} automations ${start} ${at}, more than at any other time.`}
      </p>
      <Button type="button" variant="outline" className={cn("max-md:basis-full", only ? "md:ml-auto" : "md:ml-1")} onClick={() => onOnly(!only)}>{only ? <><X aria-hidden />Show all</> : `Show only these ${n}`}</Button>
    </div>
  );
}
