import { useMemo } from "react";

import type { TimeseriesBucket } from "@/api/admin/types";
import { WeekChart } from "@/components/ui/chart-week";
import { formatCount } from "@/lib/chart";

interface UsageHeatmapProps {
  data: TimeseriesBucket[] | undefined;
  isLoading: boolean;
  title?: string;
}

const calls = (n: number) => (n === 1 ? "1 call" : `${formatCount(n)} calls`);

/** The hourly counts of a week, added up by day and hour where the reader is.
 * An hour the server sends nothing for had no calls. */
function byHour(data: TimeseriesBucket[]): number[] {
  const week = new Array<number>(168).fill(0);
  for (const b of data) {
    const at = new Date(b.bucket);
    if (Number.isNaN(at.getTime())) continue;
    week[((at.getDay() + 6) % 7) * 24 + at.getHours()]! += b.count;
  }
  return week;
}

/** When something is used, by day and hour, in a box its page has drawn. */
export function UsageHeatmap({ data, isLoading, title = "Calls by day and hour" }: UsageHeatmapProps) {
  const values = useMemo(() => byHour(data ?? []), [data]);
  return <WeekChart bare title={title} period="Last 7 days" values={values} format={calls} loading={isLoading || !data} />;
}
