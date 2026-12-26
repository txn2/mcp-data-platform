import { useState } from "react";

import { useHealthDays, type Health, type HealthDay } from "@/api/appdb/health";
import { useAppDBHealthSettings, type AppDBHealthSettings, type AppDBThresholds } from "@/api/admin/hooks";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Chart } from "@/components/ui/chart-plot";
import { FigureCard, Figures } from "@/components/ui/figure";
import { ProgressBar } from "@/components/ui/job";
import { byteTicks, formatBytesAxis, formatCount, type ChartMoment, type Measured } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import { shortName } from "../words";
import { sayLimit } from "./sayFindings";

const DAYS = 7;
/** Near it the database refuses to save anything. */
const LAST_ID = 2_100_000_000;

const percent = (n: number) => `${n}%`;

/** How the size changed over the days that were measured. */
export function sayGrowth(now: number, days: HealthDay[] | undefined): string {
  if (!days) return "";
  const first = days[0];
  if (!first || days.length < 2) return "Growth is shown after a few days";
  const by = now - first.size_bytes;
  // Less than one part in a thousand is no change worth a number.
  if (Math.abs(by) < Math.max(100_000, now / 1000)) return `No change in ${DAYS} days`;
  return `${formatBytes(Math.abs(by))} ${by > 0 ? "more" : "less"} than ${plural(days.length - 1, "day")} ago`;
}

/** A number with a limit: the bar shows how near it is, the words say it. */
function Limited({ label, shown, share, says }: { label: string; shown: string; /** From 0 to 1. */ share: number; says: string }) {
  return <FigureCard label={label} shown={shown} of={<div className="grid gap-1"><ProgressBar share={Math.min(100, share * 100)} label={label} />{says}</div>} />;
}

function limitOf(settings: AppDBHealthSettings | undefined, key: "connections_percent" | "transaction_id_age"): AppDBThresholds | undefined {
  return settings?.[key];
}

/** The four numbers that say how the database is doing. */
export function HealthFigures({ name, health: { server, connections, errors } }: { name: string; health: Health }) {
  const days = useHealthDays(name, DAYS);
  const limits = useAppDBHealthSettings();
  const failed = new Set((errors ?? []).map((e) => e.section));
  const share = connections.max ? connections.total / connections.max : 0;
  if (failed.has("server")) return null;
  return (
    <Figures>
      <FigureCard label="Size" shown={formatBytes(server.size_bytes)} of={sayGrowth(server.size_bytes, days.data)} />
      {!failed.has("connections") && <Limited label="Connections" shown={`${formatCount(connections.total)} of ${formatCount(connections.max)}`} share={share} says={sayLimit(share * 100, limitOf(limits.data, "connections_percent"), percent)} />}
      <Limited
        label="Transaction ID age"
        shown={formatCount(server.transaction_id_age)}
        share={server.transaction_id_age / LAST_ID}
        says={`The database stops saving data near 2.1 billion. ${sayLimit(server.transaction_id_age, limitOf(limits.data, "transaction_id_age"), formatCount)}`}
      />
      <FigureCard label="Cache hit rate" shown={server.cache_hit_ratio ? `${(Math.floor(server.cache_hit_ratio * 1000) / 10).toString()}%` : null} why="No reads yet" of="Share of reads from memory. 99% or more is typical. Reads from the disk are slower" />
    </Figures>
  );
}

type Shown = "size" | "open" | "dead";
interface Line {
  sub: string;
  series: string;
  of: (day: HealthDay) => number;
  format: (n: number) => string;
}

const LINES: Record<Shown, Line> = {
  size: { sub: "At the end of each day", series: "Size", of: (d) => d.size_bytes, format: formatBytes },
  open: { sub: "Daily maximum", series: "Open transactions", of: (d) => d.idle_in_transaction, format: formatCount },
  dead: { sub: "The table with the highest value, at the end of each day", series: "Dead rows", of: (d) => d.dead_percent, format: (n) => `${Math.round(n)}%` },
};

const two = (n: number) => String(n).padStart(2, "0");
const isoDay = (at: Date) => `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;

/** The last days, the ones without a number too. */
export function lastDays(count: number, days: HealthDay[], today = new Date()): { moments: ChartMoment[]; found: (HealthDay | undefined)[] } {
  const by = new Map(days.map((d) => [d.date, d]));
  const starts = Array.from({ length: count }, (_, i) => new Date(today.getFullYear(), today.getMonth(), today.getDate() - (count - 1 - i)));
  const found = starts.map((at) => by.get(isoDay(at)));
  const { moments } = momentsFrom(starts.map((at) => at.toISOString()), today.getTime());
  return { moments: moments.map((m, i) => ({ ...m, missing: !found[i] })), found };
}

/** The table that has the most dead rows now, which the line is about. */
const deadestOf = (found: (HealthDay | undefined)[]) => shortName([...found].reverse().find((d) => d?.dead_table)?.dead_table);

/** One of the three, drawn. */
function DaysChart({ shown, days, limit }: { shown: Shown; days: ReturnType<typeof useHealthDays>; limit?: number }) {
  const { sub, series, of, format } = LINES[shown];
  const { moments, found } = lastDays(DAYS, days.data ?? []);
  const values: Measured[] = found.map((d) => (d ? of(d) : null));
  const last = [...values].reverse().find((v) => v !== null) ?? null;
  const most = shown === "dead" ? deadestOf(found) : "";
  return (
    <Chart
      kind="lines"
      title={`Last ${DAYS} days`}
      sub={most ? `${sub}. Current value: ${most}` : sub}
      period="Current"
      step="day"
      moments={moments}
      series={[{ name: series, tone: 1, values, overall: last }]}
      format={format}
      {...(shown === "size" && { axis: formatBytesAxis, scale: byteTicks })}
      limit={shown === "dead" && limit ? { value: limit, label: `Warning: ${limit}%` } : undefined}
      missingWhy="The portal was not running, or the database did not respond."
      loading={!days.data && !days.isError}
      failed={days.isError}
      onRetry={() => void days.refetch()}
    />
  );
}

const CHOICES = (Object.keys(LINES) as Shown[]).map((value) => ({ value, label: LINES[value].series, text: LINES[value].series }));

/** How three of the numbers went in the last days. */
export function HealthChart({ name }: { name: string }) {
  const [shown, setShown] = useState<Shown>("size");
  const days = useHealthDays(name, DAYS);
  const limit = useAppDBHealthSettings().data?.dead_tuple_percent.warning;
  return (
    <div className="grid min-w-0 content-start gap-2">
      <SegmentedControl<Shown> label="Chart" value={shown} onChange={setShown} className="max-w-full justify-self-start" options={CHOICES} />
      {days.data?.length === 0 ? <p className="rounded-lg border bg-card px-3.5 py-3">No data yet. The first values appear within 5 minutes.</p> : <DaysChart key={shown} shown={shown} days={days} limit={limit} />}
    </div>
  );
}
