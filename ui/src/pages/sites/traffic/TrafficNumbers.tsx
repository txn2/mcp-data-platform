import type { TrafficFigures, TrafficStep } from "@/api/sites/traffic";
import { Chart } from "@/components/ui/chart-plot";
import { Figure, Figures } from "@/components/ui/figure";
import { formatShare, formatTook, type Measured } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";
import { answeredOf, failedOf, tookOf } from "./totals";

const QUIET = { word: "no requests", all: "No requests in this period." };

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
        <Figure label="Median response time" value={tookOf(now, "p50_ms")} before={was((t) => tookOf(t, "p50_ms"))} good="down" words={["slower", "faster"]} format={formatTook} none="No requests" why="No data." of={now.p95_ms === undefined ? undefined : `95th percentile: ${formatTook(now.p95_ms)}`} />
        <Figure label="Failed" value={failed} before={was(failedOf)} good="down" of={failed > 0 ? `${formatShare(failed, now.requests)} of all requests` : undefined} />
        <Figure label="Rejected" value={now.refused} before={was((t) => t.refused)} good="down" of="Requests over the limit of the site" />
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
  const sub = `Per ${step}`;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-2">
      <Chart
        title="Requests" sub={`${sub}, by result`} kind="bars" moments={shown} step={step} period={period}
        series={[
          { name: "Successful", tone: 1, values: each(answeredOf) },
          { name: "Redirected", tone: "other", values: each((s) => s.classes["3xx"] ?? 0) },
          { name: "Not found", tone: "warn", values: each((s) => s.classes["4xx"] ?? 0) },
          { name: "Failed or rejected", tone: "error", values: each((s) => s.classes["5xx"] ?? 0) },
        ]}
      />
      <Chart
        title="Response time" sub={sub} kind="lines" moments={shown} step={step} period={period} format={formatTook} nothing={QUIET}
        series={[{ name: "Median", tone: 1, ...time("p50_ms") }, { name: "95th percentile", tone: 2, ...time("p95_ms") }, { name: "99th percentile", tone: 3, ...time("p99_ms") }]}
      />
    </div>
  );
}
