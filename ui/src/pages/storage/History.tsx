import { useMemo, useState } from "react";

import { useStorageHistory } from "@/api/admin/hooks/storage";
import type { StoragePoint } from "@/api/admin/types";
import { Chart } from "@/components/ui/chart-plot";
import { ShowAs } from "@/components/ui/document-parts";
import { useIsMobile } from "@/hooks/useIsMobile";
import { byteTicks, formatBytesAxis } from "@/lib/chart";
import { momentsFrom, RANGES } from "@/lib/chartTime";
import { formatBytes } from "@/lib/format";
import type { Place } from "./stores";
import { sayGrowth } from "./words";

const SPANS = { "7d": 7, "30d": 30, "90d": 90, "180d": 180 };
type Span = keyof typeof SPANS;

const midnight = (at: Date) => new Date(at.getFullYear(), at.getMonth(), at.getDate());

/** One value for each day, null for a day on which nothing was measured. */
export function byDay(points: StoragePoint[], days: number, now = new Date()) {
  const used = new Map(points.map((p) => [midnight(new Date(p.at)).getTime(), p.used_bytes]));
  const today = midnight(now);
  const starts = Array.from({ length: days }, (_, i) => new Date(today.getFullYear(), today.getMonth(), today.getDate() - (days - 1 - i)));
  const values = starts.map((d) => used.get(d.getTime()) ?? null);
  const { moments, step } = momentsFrom(starts.map((d) => d.toISOString()), now.getTime());
  return { moments: moments.map((m, i) => ({ ...m, missing: values[i] === null })), step, values };
}

function sayBoth({ growth7, growth30 }: Place) {
  if (growth7 === null || growth30 === null) return "";
  return `${sayGrowth(growth7)} in the last 7 days, ${sayGrowth(growth30)} in the last 30 days.`;
}

/** How a place grew, with the limit it has. */
export function History({ place }: { place: Place }) {
  const [span, setSpan] = useState<Span>("30d");
  const phone = useIsMobile();
  const { data, isPending, isError, refetch } = useStorageHistory(place.store, SPANS[span]);
  const { moments, step, values } = useMemo(() => byDay(data?.points ?? [], SPANS[span]), [data, span]);
  const limit = place.total !== null && place.from !== "shared" ? { value: place.total, label: `Limit: ${formatBytes(place.total)}` } : undefined;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <ShowAs label="Time shown" value={span} onChange={setSpan} options={(Object.keys(SPANS) as Span[]).map((s) => ({ value: s, label: phone ? RANGES[s].short : RANGES[s].label }))} />
        <span className="text-muted-foreground">{sayBoth(place)}</span>
      </div>
      <Chart
        kind="lines"
        title="How it grew"
        sub="At the end of each day"
        height={phone ? 180 : 210}
        loading={isPending}
        failed={isError}
        onRetry={() => void refetch()}
        moments={moments}
        step={step}
        period="Now"
        format={formatBytes}
        axis={formatBytesAxis}
        scale={byteTicks}
        limit={limit}
        missingWhy="Where nothing is drawn, it was not measured."
        series={[{ name: "Used", tone: 1, values, overall: place.used }]}
      />
    </div>
  );
}
