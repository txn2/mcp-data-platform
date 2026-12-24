import { Chart } from "@/components/ui/chart-plot";
import { total } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";

/** ThroughputPoint is the jobs completed in one step ending at t (ms). */
export interface ThroughputPoint {
  t: number;
  count: number;
}

/** Index jobs finished over time, in a box its page has drawn. */
export function IndexThroughputTimeline({ points, height = 140 }: { points: ThroughputPoint[]; height?: number }) {
  const sorted = [...points].sort((a, b) => a.t - b.t);
  const counts = sorted.map((p) => p.count);
  if (total(counts) <= 0) {
    return (
      <div className="flex items-center justify-center rounded-md border border-dashed text-sm text-muted-foreground" style={{ height }}>
        No jobs completed in this window.
      </div>
    );
  }
  const { moments, step } = momentsFrom(sorted.map((p) => new Date(p.t).toISOString()));
  return (
    <Chart bare title="Completed index jobs" kind="bars" moments={moments.map((m) => ({ ...m, open: false }))} step={step} period="In all" series={[{ name: "Jobs", tone: 1, values: counts }]} height={height} />
  );
}
