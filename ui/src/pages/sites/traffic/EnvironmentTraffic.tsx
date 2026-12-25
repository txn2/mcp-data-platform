import type { TrafficTotals } from "@/api/sites/traffic";
import type { Site } from "@/api/sites/site";
import { SectionCard } from "@/components/patterns/SectionCard";
import { formatCount, formatShare, formatTook } from "@/lib/chart";
import { Quiet } from "../parts";
import { failedOf, tookOf } from "./totals";

const took = (t: TrafficTotals, which: "p50_ms" | "p95_ms") => {
  const ms = tookOf(t, which);
  return ms === null ? "Not measured" : formatTook(ms);
};

/** The same numbers for each environment, under each other. */
export function EnvironmentTraffic({ site, of }: { site: Site; of: Record<string, TrafficTotals> }) {
  return (
    <SectionCard title="Each environment">
      <ul className="divide-y">
        {site.environments.map((e) => {
          const t = of[e.name];
          return (
            <li key={e.name} className="grid gap-x-4 gap-y-1 py-2.5 first:pt-0 last:pb-0 md:grid-cols-[minmax(6rem,1fr)_minmax(0,5fr)]">
              <b className="font-semibold wrap-anywhere">{e.name}</b>
              {t && t.requests > 0 ? <Row of={t} /> : <Quiet>{e.release ? "No requests in this time" : "No release yet"}</Quiet>}
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}

function Row({ of: t }: { of: TrafficTotals }) {
  const failed = failedOf(t);
  const cells: [string, string][] = [
    ["Requests", formatCount(t.requests)],
    ["Not found", formatCount(t.classes["4xx"] ?? 0)],
    ["Failed", failed ? `${formatCount(failed)}, ${formatShare(failed, t.requests)}` : "0"],
    ["Half answered within", took(t, "p50_ms")],
    ["19 of 20 within", took(t, "p95_ms")],
  ];
  return <dl className="grid grid-cols-2 gap-x-4 gap-y-1.5 md:grid-cols-5">{cells.map(([name, value]) => <div key={name}><dt className="text-xs text-muted-foreground">{name}</dt><dd className="tabular-nums">{value}</dd></div>)}</dl>;
}
