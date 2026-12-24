import { Chart, type ChartSeries } from "@/components/ui/chart-plot";
import { formatCount, total } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";
import type { StatusStackBucket } from "@/pages/audit/promql";

interface StatusStackChartProps {
  data: StatusStackBucket[];
  isLoading: boolean;
  height?: number;
}

const CLASSES = [["2xx", 1], ["4xx", "warn"], ["5xx", "error"]] as const;
const perSecond = (n: number) => `${formatCount(n)}/s`;

/** How many requests a second got each class of answer, in a box its page has
 * drawn. */
export function StatusStackChart({ data, isLoading, height = 220 }: StatusStackChartProps) {
  const { moments, step } = momentsFrom(data.map((b) => b.bucket));
  const series = CLASSES.map(([name, tone]): ChartSeries => {
    const values = data.map((b) => b[name]);
    // A rate has no sum, so the whole time is said as its average.
    return { name, tone, values, overall: total(values) / Math.max(1, values.length) };
  });
  return (
    <Chart
      bare
      title="Requests by status class"
      kind="bars"
      moments={moments}
      step={step}
      period="On average"
      series={series}
      format={perSecond}
      height={height}
      loading={isLoading}
      nothing={{ word: "nothing", all: "No traffic in this window." }}
    />
  );
}
