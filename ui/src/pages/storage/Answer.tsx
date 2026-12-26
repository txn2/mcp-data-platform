import { CircleCheck, Info, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { hasNoLimit, isNew, sayFull, worstOf, type Place } from "./stores";
import { sayMeasured, SETTINGS } from "./words";

const theName = (p: Place) => (p.from === "limit" ? "The database" : p.name);

/** What happens when it is full. */
function sayMeans(p: Place) {
  if (p.from === "limit") return "The limit is the disk size set in Settings. When the disk is full, nothing can be saved.";
  if (p.from === "budget") return "The limit is used only for this page and its alerts. Files can still be saved above the limit.";
  return p.spool ? "When it is full, new webhooks are rejected." : "When they are full, new files cannot be saved.";
}

function sayWorst(p: Place): string {
  const when = sayFull(p);
  if (when === "now") return `${theName(p)} is full`;
  if (!when || when.startsWith("in more")) return `${theName(p)} is ${Math.floor(p.percent ?? 0)}% full`;
  const full = p.from === "limit" || p.from === "budget" ? "will reach its limit" : "will be full";
  return `${theName(p)} ${full} ${when}`;
}

const sayOthers = (n: number) => (n === 0 ? "" : ` ${n === 1 ? "One more location is" : `${sayCount(n)} more locations are`} nearly full.`);

interface Props {
  places: Place[];
  /** Shows how a place grew. */
  onHistory: (store: string) => void;
  onTables: () => void;
  go: (path: string) => void;
}

function Worst({ worst, others, onHistory, onTables, go }: Omit<Props, "places"> & { worst: Place; others: number }) {
  const entered = worst.from === "limit" || worst.from === "budget";
  return (
    <Card role="region" aria-label="Needs attention" className={cn("gap-2 border-l-4 px-3.5 py-3", worst.level === "critical" ? "border-l-destructive" : "border-l-warn")}>
      <h2 className="flex gap-2 text-base font-semibold wrap-anywhere"><TriangleAlert aria-hidden className={cn("mt-0.5 size-4.5 shrink-0", worst.level === "critical" ? "text-destructive" : "text-warn")} />{sayWorst(worst)}</h2>
      <p>{worst.total !== null && `${formatBytes(Math.max(worst.total - worst.used, 0))} free. `}{sayMeans(worst)}{sayOthers(others)}</p>
      <div className="flex flex-wrap gap-2">
        {worst.from === "limit" ? <Button type="button" onClick={onTables}>View largest tables</Button> : <Button type="button" onClick={() => onHistory(worst.store)}>View growth</Button>}
        {entered && <Button type="button" variant="outline" onClick={() => go(SETTINGS)}>Change limit</Button>}
      </div>
    </Card>
  );
}

/** Nothing is getting full, as far as that is known. */
function sayFine(places: Place[]) {
  const without = places.filter(hasNoLimit);
  if (places.every((p) => isNew(p) || p.unread)) return { known: true, title: "No storage location is nearly full", why: sayMeasured(places.find(isNew)) };
  if (without.length > 0) {
    const one = without.length === 1;
    return {
      known: false,
      title: `There is no estimate for when ${one ? (without[0]!.from === "limit" ? "the database" : without[0]!.name) : `${sayCount(without.length)} of ${plural(places.length, "location")}`} will be full`,
      why: `${one ? "It has" : "They have"} no limit. Set a limit to see an estimate.`,
    };
  }
  const all = !places.some((p) => p.unread);
  return { known: true, title: `No ${all ? "" : "measured "}location will be full in the next 30 days`, why: "Set up alerts to be notified when a location is nearly full." };
}

/** The answer to why somebody comes here: whether anything will be full soon, what, and when. */
export function Answer({ places, ...act }: Props) {
  const [worst, ...others] = worstOf(places);
  if (worst) return <Worst worst={worst} others={others.length} {...act} />;
  const { known, title, why } = sayFine(places);
  const unread = places.filter((p) => p.unread).length;
  const Sign = known ? CircleCheck : Info;
  return (
    <Card role="region" aria-label="Needs attention" className="gap-1.5 px-3.5 py-3">
      <h2 className="flex gap-2 text-base font-semibold wrap-anywhere"><Sign aria-hidden className={cn("mt-0.5 size-4.5 shrink-0", known ? "text-ok" : "text-muted-foreground")} />{title}</h2>
      <p className="text-muted-foreground">{why}{unread > 0 && ` ${unread === 1 ? "One location" : `${sayCount(unread)} locations`} could not be measured.`} <InnerLink inText to={SETTINGS} go={act.go}>Alert recipients</InnerLink></p>
    </Card>
  );
}
