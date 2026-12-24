import type { BreakdownEntry } from "@/api/admin/types";
import { Breakdown } from "@/components/ui/chart-breakdown";

interface BarChartProps {
  data: BreakdownEntry[] | undefined;
  isLoading: boolean;
  /** @deprecated The list is as high as its rows. */
  height?: number;
  /** @deprecated Every breakdown has the same color. */
  color?: string;
  /** What to call a dimension: a tool's title for its name. */
  labelMap?: Record<string, string>;
  title?: string;
}

/** Which ones, the largest first, in a box its page has drawn. */
export function BreakdownBarChart({ data, isLoading, labelMap, title = "The largest first" }: BarChartProps) {
  const rows = (data ?? []).map((d) => ({ key: d.dimension, name: labelMap?.[d.dimension] ?? d.dimension, value: d.count }));
  return <Breakdown bare title={title} rows={rows} none="Nothing happened in this time." loading={isLoading || !data} />;
}
