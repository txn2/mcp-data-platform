import { Chart } from "@/components/ui/chart-plot";
import { momentsFrom } from "@/lib/chartTime";
import type { TrendPoint } from "@/pages/audit/health";

interface TrendAreaProps {
  data: TrendPoint[];
  /** @deprecated One line has the one color every chart begins with. */
  color?: string;
  height?: number;
  format: (v: number) => string;
  /** What is measured. */
  title?: string;
}

/** One measure of a node over time, in a box its page has drawn. */
export function TrendArea({ data, height = 130, format, title = "Value" }: TrendAreaProps) {
  // The usual case right after a node restarts.
  if (data.length < 2) {
    return (
      <div className="flex items-center justify-center rounded-md border border-dashed text-xs text-muted-foreground" style={{ height }}>
        Building history…
      </div>
    );
  }
  const { moments, step } = momentsFrom(data.map((p) => new Date(p.t * 1000).toISOString()));
  const values = data.map((p) => p.value);
  return (
    <Chart
      bare
      title={title}
      kind="lines"
      moments={moments.map((m) => ({ ...m, open: false }))}
      step={step}
      period="Now"
      series={[{ name: title, tone: 1, values, overall: values[values.length - 1]! }]}
      format={format}
      height={height}
    />
  );
}
