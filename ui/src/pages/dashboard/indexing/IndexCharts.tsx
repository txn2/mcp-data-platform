import { useIndexEnded, type IndexEnded } from "@/api/admin/hooks/indexing";
import { Chart } from "@/components/ui/chart-plot";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { formatTook } from "@/lib/chart";
import { forEach, momentsFrom, sayRange } from "@/lib/chartTime";
import { plural } from "@/lib/values";
import { stepOf, today, withRange, type Filters } from "../address";
import type { TabProps } from "../DashboardPage";
import { TWO } from "../Numbers";

const NOTHING = "Nothing was indexed in this time.";
const NONE: IndexEnded = { now: { indexed: 0, failed: 0 }, steps: [], step: "day", kept_days: 0 };

/** How many runs ended and how long one took, from the runs that the platform keeps. */
export function IndexCharts({ place: { range, at }, currentPath, onNavigate, onRuns }: TabProps & { onRuns: (filters: Filters) => void }) {
  const { data, isPending, isError, refetch } = useIndexEnded(at);
  const { now, steps, step: size, kept_days: kept } = data ?? NONE;
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const all = steps.map((s) => s.indexed + s.failed);
  const common = { moments, step, period: sayRange(range, today()), loading: isPending, failed: isError && !data, onRetry: () => void refetch() };
  return (
    <>
      <TimeRangeControl ranges={["1h", "6h", "24h", "7d"]} value={range} compared="For the two charts" keeps={kept || undefined} onChange={(next) => onNavigate(withRange(currentPath, next), { replace: true })} />
      <div className={TWO}>
        <Chart
          {...common}
          title="Runs that ended" sub={forEach(step)} kind="bars"
          nothing={{ word: "none", all: NOTHING }}
          series={[{ name: "Indexed", tone: 1, values: steps.map((s) => s.indexed) }, { name: "Failed", tone: "error", values: steps.map((s) => s.failed) }]}
          open={{ label: (i) => `Show the ${plural(all[i]!, "run")}`, run: (i) => onRuns({ at: stepOf(steps, i, size), st: ["succeeded", "failed"] }) }}
        />
        <Chart
          {...common}
          title="How long one run took" sub={forEach(step)} kind="lines" format={formatTook}
          nothing={{ word: "nothing to time", all: NOTHING }}
          series={[
            { name: "Half took less than", tone: 1, values: steps.map((s) => s.median_ms ?? null), overall: now.median_ms ?? null },
            { name: "19 of 20 took less than", tone: 2, values: steps.map((s) => s.p95_ms ?? null), overall: now.p95_ms ?? null },
          ]}
        />
      </div>
    </>
  );
}
