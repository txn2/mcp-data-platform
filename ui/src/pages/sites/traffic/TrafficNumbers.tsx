import type { TrafficFigures, TrafficStep } from "@/api/sites/traffic";
import { Chart } from "@/components/ui/chart-plot";
import { Figure, Figures } from "@/components/ui/figure";
import { formatShare, formatTook, type Measured } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";
import { answeredOf, failedOf, tookOf } from "./totals";

const NOT_RECORDED = "Nothing was recorded then.";
const QUIET = { word: "no request", all: "There were no requests in this time." };

/** The numbers of a site in one time, beside those of the time before. */
export function TrafficNumbers({ data, period }: { data: TrafficFigures; period: string }) {
  const { total: now, before } = data;
  // Without a time before, the line under the choice of the time says why.
  const was = (value: (t: typeof now) => Measured) => (before ? value(before) : undefined);
  const failed = failedOf(now);
  return (
    <>
      <Figures>
        <Figure label="Requests" value={now.requests} before={was((t) => t.requests)} of={now.requests > 0 ? `${formatShare(now.cached, now.requests)} came from the cache` : undefined} />
        <Figure label="Half answered within" value={tookOf(now, "p50_ms")} before={was((t) => tookOf(t, "p50_ms"))} good="down" words={["slower", "faster"]} format={formatTook} none="No requests" why="There is no time to show." of={now.p95_ms === undefined ? undefined : `19 of 20 within ${formatTook(now.p95_ms)}`} />
        <Figure label="Failed" value={failed} before={was(failedOf)} good="down" of={failed > 0 ? `${formatShare(failed, now.requests)} of all requests` : undefined} />
        <Figure label="Turned away" value={now.refused} before={was((t) => t.refused)} good="down" of="More requests than the site can answer at once" />
      </Figures>
      <Charts data={data} period={period} />
    </>
  );
}

function Charts({ data: { steps, total }, period }: { data: TrafficFigures; period: string }) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const shown = moments.map((m, i) => ({ ...m, missing: steps[i]!.unmeasured ?? false }));
  const each = (value: (s: TrafficStep) => Measured) => steps.map((s) => (s.unmeasured ? null : value(s)));
  const time = (which: "p50_ms" | "p95_ms" | "p99_ms") => ({ values: each((s) => tookOf(s, which)), overall: tookOf(total, which) });
  const sub = `For each ${step}`;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-2">
      <Chart
        title="Requests" sub={`${sub}, by result`} kind="bars" moments={shown} step={step} period={period} missingWhy={NOT_RECORDED}
        series={[
          { name: "Answered", tone: 1, values: each(answeredOf) },
          { name: "Redirected", tone: "other", values: each((s) => s.classes["3xx"] ?? 0) },
          { name: "Not found", tone: "warn", values: each((s) => s.classes["4xx"] ?? 0) },
          { name: "Failed or turned away", tone: "error", values: each((s) => s.classes["5xx"] ?? 0) },
        ]}
      />
      <Chart
        title="Time until the answer" sub={sub} kind="lines" moments={shown} step={step} period={period} format={formatTook} missingWhy={NOT_RECORDED} nothing={QUIET}
        series={[{ name: "Half within", tone: 1, ...time("p50_ms") }, { name: "19 of 20 within", tone: 2, ...time("p95_ms") }, { name: "99 of 100 within", tone: 3, ...time("p99_ms") }]}
      />
    </div>
  );
}
