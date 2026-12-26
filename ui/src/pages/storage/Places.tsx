import { useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight, TriangleAlert } from "lucide-react";

import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Meter } from "@/components/ui/figure";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { sayCount, sayDateAndHour } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { History } from "./History";
import { hasNoLimit, isNew, sayFull, type Place } from "./stores";
import { sayGrowth, sayMeasured, SETTINGS } from "./words";

const FIRST = 8;
const upper = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

const MARKS = { critical: "Almost full", warning: "Nearly full" };
function Mark({ place: { level, unread } }: { place: Place }) {
  if (!level) return null;
  const word = level === "unread" ? (unread?.why === "not_reporting" ? "Not reporting" : "Not available") : MARKS[level];
  return <span className="inline-flex items-center gap-1"><TriangleAlert aria-hidden className={cn("size-3.5", level === "warning" ? "text-warn" : "text-destructive")} />{word}</span>;
}

const TONES = { critical: "error", warning: "warn", unread: 1, "": 1 } as const;

function sayRoom({ total, used, percent, from }: Place): string {
  if (total === null) return "";
  return from === "shared" ? `. ${formatBytes(Math.max(total - used, 0))} free on the disks` : ` of ${formatBytes(total)}, ${Math.floor(percent ?? 0)}%`;
}

/** What is used, and of how much. */
function Used({ place: p, go }: { place: Place; go: (path: string) => void }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-1">
      {p.percent !== null && <Meter label={`Space used: ${p.name}`} percent={p.percent} tone={TONES[p.level]} says={`${Math.floor(p.percent)}% used`} />}
      <span>
        {formatBytes(p.used)}
        <span className="text-muted-foreground">{sayRoom(p)}</span>
      </span>
      {p.spool && <span className="text-muted-foreground">Webhooks waiting: {formatBytes(p.spool.bytes)} of {formatBytes(p.spool.max_bytes)}. Reported <When at={p.spool.updated_at} /></span>}
      {p.total === null && p.from === "shared" && <span className="text-muted-foreground">The free disk space is not available now.</span>}
      {hasNoLimit(p) && <span className="text-muted-foreground">No limit set. <InnerLink inText to={SETTINGS} go={go}>Set a limit</InnerLink></span>}
    </div>
  );
}

const FASTER = 1.15, SLOWER = 0.85;

function sayCompared(week: number, month: number) {
  if (week > month * FASTER) return "faster than in the last 30 days";
  return week < month * SLOWER ? "slower than in the last 30 days" : "same as in the last 30 days";
}

function Growth({ place: p }: { place: Place }) {
  if (isNew(p)) return <span className="text-muted-foreground">{sayMeasured(p)}</span>;
  if (!p.growth7) return <span className="text-muted-foreground">None</span>;
  return <>{sayGrowth(p.growth7)}{p.growth30 !== null && <span className="block text-muted-foreground">{sayCompared(p.growth7, p.growth30)}</span>}</>;
}

function sayWhen(p: Place): string {
  if (p.from === "shared" && p.total !== null) return "Limited by the disks";
  if (p.total === null) return "Unknown";
  if (isNew(p)) return "Not available yet";
  return upper(sayFull(p)) || "No growth";
}

function Unread({ place: { unread, used, total } }: { place: Place }) {
  const numbers = `${formatBytes(used)}${total === null ? "" : ` of ${formatBytes(total)}`}`;
  const at = unread && sayDateAndHour(new Date(unread.at));
  return <p className="xl:col-span-3">{unread?.why === "not_reporting" ? `This server has not reported since ${at}. Last reported values: ` : `The file storage servers did not respond. Values from ${at}: `}{numbers}.</p>;
}

function Row({ place, open, onOpen, go }: { place: Place; open: boolean; onOpen: () => void; go: (path: string) => void }) {
  const box = useRef<HTMLLIElement>(null);
  // Also opened from the answer on top, further up than what opens.
  useEffect(() => {
    if (open) box.current?.scrollIntoView?.({ block: "nearest" });
  }, [open]);
  const Sign = open ? ChevronDown : ChevronRight;
  return (
    <li ref={box} aria-label={place.name} className="grid grid-cols-[minmax(0,1fr)] gap-3 border-b py-3 first:pt-0 last:border-b-0">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-x-5 gap-y-2 md:grid-cols-2 xl:grid-cols-[minmax(0,1.2fr)_minmax(0,1.2fr)_minmax(0,0.9fr)_minmax(0,1fr)_auto]">
        <div className="grid content-start gap-0.5 wrap-anywhere">
          <h3 className="font-semibold">{place.name}</h3>
          <Mark place={place} />
          {place.about && <span className="text-muted-foreground">{place.about}</span>}
        </div>
        {place.unread ? <Unread place={place} /> : (
          <>
            <Used place={place} go={go} />
            <div><h4 className="font-medium">7-day growth</h4><Growth place={place} /></div>
            <div><h4 className="font-medium">Estimated full</h4>{sayWhen(place)}</div>
          </>
        )}
        <div className="max-xl:-ml-2"><Button type="button" variant="ghost" aria-expanded={open} aria-label={`History of ${place.name}`} className="text-link" onClick={onOpen}><Sign aria-hidden />History</Button></div>
      </div>
      {open && <History place={place} />}
    </li>
  );
}

/** Each place, how full it is, how it grows and when it is full. */
export function Places({ places, opened, onOpen, go }: { places: Place[]; opened: string; onOpen: (store: string) => void; go: (path: string) => void }) {
  const [all, setAll] = useState(false);
  const shown = all ? places : places.filter((p, i) => i < FIRST || p.store === opened);
  return (
    <SectionCard title="Storage locations">
      <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
        <ul className="w-full">{shown.map((p) => <Row key={p.store} place={p} open={p.store === opened} onOpen={() => onOpen(p.store === opened ? "" : p.store)} go={go} />)}</ul>
        {places.length > FIRST && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(places.length)}`}</Button>}
        <p className="text-muted-foreground">The estimate is based on the growth in the last 7 days and in the last 30 days. If the two differ, both dates are shown.</p>
      </div>
    </SectionCard>
  );
}
