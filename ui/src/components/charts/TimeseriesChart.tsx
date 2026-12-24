import type { TimeseriesBucket } from "@/api/admin/types";
import { Chart, type ChartSeries } from "@/components/ui/chart-plot";
import { total } from "@/lib/chart";
import { momentsFrom, RANGES } from "@/lib/chartTime";

export interface TimeseriesSeries {
  dataKey: keyof TimeseriesBucket;
  name: string;
  /** @deprecated The chart gives each series its color. */
  stroke?: string;
}

const DEFAULT_SERIES: TimeseriesSeries[] = [
  { dataKey: "success_count", name: "Success" },
  { dataKey: "error_count", name: "Errors" },
];

interface TimeseriesChartProps {
  data: TimeseriesBucket[] | undefined;
  isLoading: boolean;
  height?: number;
  preset?: "1h" | "6h" | "24h" | "7d";
  /** One is drawn as a rate, a line whose average is said. Several are parts of a
   * whole, drawn as bars. Defaults to the success and error split. */
  series?: TimeseriesSeries[];
  title?: string;
}

/** Counts, or one rate, over time, in a box its page has drawn. */
export function TimeseriesChart({ data, isLoading, height = 200, preset, series = DEFAULT_SERIES, title = "Activity over time" }: TimeseriesChartProps) {
  const { moments, step } = momentsFrom((data ?? []).map((b) => b.bucket));
  const rate = series.length === 1;
  const period = preset ? `Last ${preset === "1h" ? "hour" : RANGES[preset].label}` : "In all";
  const drawn = series.map((s, i): ChartSeries => {
    const values = (data ?? []).map((b) => Number(b[s.dataKey] ?? 0));
    return {
      name: s.name,
      tone: s.dataKey === "error_count" ? "error" : i === 0 ? 1 : 2,
      values,
      overall: rate ? total(values) / Math.max(1, values.length) : undefined,
    };
  });
  return (
    <Chart
      bare
      title={title}
      kind={rate ? "lines" : "bars"}
      moments={moments}
      step={step}
      period={rate ? `${period}, on average` : period}
      series={drawn}
      height={height}
      loading={isLoading || !data}
      nothing={{ word: "nothing", all: "Nothing happened in this time." }}
    />
  );
}
