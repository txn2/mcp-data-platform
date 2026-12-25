import * as React from "react";

import { useIndexMissing, type IndexKind } from "@/api/admin/hooks/indexing";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { Status } from "@/components/ui/status";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatCount } from "@/lib/chart";
import { whyNot } from "@/lib/discussion";
import type { Tone } from "@/lib/status";
import { toast } from "@/lib/toast";
import { plural, sayWhen } from "@/lib/values";

const FIRST_ON_PHONE = 4;

/** Rounded down to one decimal: 100 only when all are there. */
const covered = ({ indexed, expected }: IndexKind) => (expected > 0 ? Math.min(100, Math.floor((indexed / expected) * 1000) / 10) : 100);

function standing({ failed, left, missing, known, indexed }: IndexKind): { word: string; tone: Tone } {
  if (failed > 0) return { word: `${formatCount(failed)} failed`, tone: "bad" };
  if (left > 0) return { word: `Being indexed, ${formatCount(left)} left`, tone: "go" };
  if (missing > 0) return { word: `${formatCount(missing)} missing`, tone: "warn" };
  if (indexed === 0) return { word: "None yet", tone: "off" };
  return { word: known ? "All" : "Up to date", tone: "ok" };
}

function sayHowMany(kind: IndexKind): string {
  const { indexed, expected, known, missing, last_at: at } = kind;
  if (indexed === 0 && expected === 0) return "Nothing to index";
  const of = known ? `${formatCount(indexed)} of ${plural(expected, "part")}${missing > 0 ? `, ${covered(kind)}%` : ""}` : plural(indexed, "part");
  return `${of}.${at ? ` Last ${sayWhen(new Date(at))}` : ""}`;
}

function Kind({ kind, off }: { kind: IndexKind; off: boolean }) {
  const fix = useIndexMissing();
  const { word, tone } = standing(kind);
  const share = covered(kind);
  const run = async () => {
    try {
      const { count } = await fix.mutateAsync(kind.kind);
      toast({ text: count > 0 ? `${plural(count, "item")} will be indexed again` : "Nothing is missing any more" });
    } catch (e) {
      toast({ text: `Not started: ${whyNot(e)}` });
    }
  };
  return (
    <li className="grid content-start gap-1">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3"><h4 className="font-semibold">{kind.name}</h4>{!off && <Status word={word} tone={tone} />}</div>
      {kind.known && kind.expected > 0 && (
        <div role="meter" aria-label={`${kind.name} indexed`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={share} aria-valuetext={`${share}%`} className="h-1.5 overflow-hidden rounded-full bg-muted"><div className="h-full rounded-full bg-primary" style={{ width: `${share}%` }} /></div>
      )}
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-xs text-muted-foreground">{sayHowMany(kind)}</span>
        {!off && kind.left === 0 && (kind.missing > 0 || kind.failed > 0) && <Button type="button" variant="link" className="px-0" busy={fix.isPending && "Starting…"} aria-label={`Index the missing: ${kind.name}`} onClick={() => void run()}>Index the missing</Button>}
      </div>
    </li>
  );
}

function sayAll(kinds: IndexKind[]): string {
  const missing = kinds.filter((k) => k.failed > 0 || k.missing > 0).length;
  const running = kinds.filter((k) => k.left > 0).length;
  if (missing === 0 && running === 0) return "Everything is indexed.";
  return [missing > 0 && `${plural(missing, "kind")} of content with something missing`, running > 0 && `${running} being indexed`].filter(Boolean).join(", ");
}

/** How much of each kind of content search finds by meaning. What failed stands first. */
export function Kinds({ kinds, off }: { kinds: IndexKind[]; off: boolean }) {
  const phone = useIsMobile();
  const [all, setAll] = React.useState(false);
  const rank = (k: IndexKind) => (k.failed > 0 ? 0 : k.left > 0 ? 1 : k.missing > 0 ? 2 : 3);
  const sorted = [...kinds].sort((a, b) => rank(a) - rank(b));
  const few = phone && !all;
  if (kinds.length === 0) return <ChartFrame title="What is indexed" height={40}><p>Nothing on this platform is set up to be indexed.</p></ChartFrame>;
  return (
    <ChartFrame title="What is indexed" sub={off ? "As it was when there was an embedding service" : sayAll(kinds)} height={260}>
      <ul className="grid gap-x-8 gap-y-4 py-1 sm:grid-cols-2 xl:grid-cols-3">{(few ? sorted.slice(0, FIRST_ON_PHONE) : sorted).map((k) => <Kind key={k.kind} kind={k} off={off} />)}</ul>
      {phone && kinds.length > FIRST_ON_PHONE && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${kinds.length} kinds`}</Button>}
    </ChartFrame>
  );
}
