import { ChevronLeft, ChevronRight, ClipboardList } from "lucide-react";

import { useMyEntries, type EntryDay, type Logged } from "@/api/portal/hooks/logs";
import { sayEntries } from "@/components/logs/logWords";
import { Button, IconButton } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { sayWeekdayAlone } from "@/lib/values";
import { cn } from "@/lib/utils";
import { EntryTable } from "../projects/logs/EntryTable";
import { PartCard } from "../projects/parts";
import { mondayOf } from "../projects/reports/reportAddress";
import { capital, dayFromNow, nearDay, sayDay } from "../projects/work/workWords";
import type { PartProps } from "./WorkItems";

const noon = (day: string) => new Date(`${day}T12:00:00`);
const daysAfter = (day: string, n: number) => dayFromNow(n, noon(day));

/** The Monday that the address names, or of this week. A day that is none, or is still to come, is passed over. */
function weekIn(location: string): string {
  const now = mondayOf();
  const asked = new URL(location, "http://portal").searchParams.get("week") ?? "";
  if (!/^\d{4}-\d{2}-\d{2}$/.test(asked) || Number.isNaN(noon(asked).getTime())) return now;
  const monday = mondayOf(0, noon(asked));
  return monday < now ? monday : now;
}

/** What the reader, or an assistant for them, recorded in any project, a week at a time (#3712). */
export function MyEntries({ location, onNavigate }: PartProps) {
  const from = weekIn(location);
  const to = daysAfter(from, 6);
  const current = from === mondayOf();
  const { data, isError, isPlaceholderData, refetch } = useMyEntries(from, to);
  const go = (monday: string) => onNavigate(`/work${monday === mondayOf() ? "" : `?week=${monday}`}#my-entries`, { replace: true });
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <IconButton label="Week before" variant="outline" onClick={() => go(daysAfter(from, -7))}><ChevronLeft aria-hidden /></IconButton>
        <b role="status" className="min-w-36 text-center tabular-nums">{sayDay(from)} to {sayDay(to)}</b>
        <IconButton label="Week after" variant="outline" disabled={current} onClick={() => go(daysAfter(from, 7))}><ChevronRight aria-hidden /></IconButton>
        {!current && <Button type="button" variant="outline" onClick={() => go(mondayOf())}>This week</Button>}
      </div>
      {!data && <Card className="px-5 py-0">{isError ? <NotLoaded what="Your entries" onRetry={() => void refetch()} /> : <Loading label="Loading your entries" onRestart={() => void refetch()} />}</Card>}
      {data && (
        <div aria-busy={isPlaceholderData} className={cn("grid grid-cols-[minmax(0,1fr)] gap-3", isPlaceholderData && "opacity-70")}>
          {data.days.length === 0 && <Card className="px-5 py-0"><Say icon={ClipboardList} title={current ? "No entries this week" : "No entries in this week"}>Entries you or your assistant record in any project appear here.</Say></Card>}
          {data.totals.length > 0 && <Totals of={data.totals} />}
          {data.days.map((d) => <Day key={d.day} of={d} onNavigate={onNavigate} />)}
        </div>
      )}
    </>
  );
}

/** Each log with what its entries of the week add up to. */
const Totals = ({ of }: { of: Logged[] }) => (
  <Card role="region" aria-label="Totals of the week" className="flex flex-row flex-wrap gap-x-7 gap-y-3 px-4 py-3">
    {of.map((l) => (
      <div key={l.log} className="grid">
        <b className="text-lg leading-snug tabular-nums">{l.totals.length > 0 ? l.totals.map((t) => t.text).join(" · ") : l.count}</b>
        <span className="text-xs text-muted-foreground">{l.label}, {sayEntries(l.count)}</span>
      </div>
    ))}
  </Card>
);

function Day({ of: { day, totals, entries }, onNavigate }: { of: EntryDay } & Pick<PartProps, "onNavigate">) {
  const name = capital(nearDay(day));
  return (
    <PartCard title={name} said={sayWeekdayAlone(noon(day))} side={totals.length > 0 && <b className="tabular-nums">{totals.map((t) => t.text).join(" · ")}</b>}>
      <EntryTable entries={entries} columns={["log", "on"]} onNavigate={onNavigate} />
    </PartCard>
  );
}
