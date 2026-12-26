import type { RunNumbers, RunPart } from "@/api/automations/runs";
import { useRunNumbers } from "@/api/automations/runs";
import { Breakdown, type BreakdownRow } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { Figure, FigureCard, Figures } from "@/components/ui/figure";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { formatShare } from "@/lib/chart";
import { momentsFrom, sayRange, type TimeRange } from "@/lib/chartTime";
import { sayCount, sayDateAndHour, sayDuration, sayHour } from "@/lib/values";
import { countedIn } from "@/pages/dashboard/address";
import { useRange } from "../parts/useRange";
import { titleOf, type Navigate } from "../words";

// The runs of the whole platform in numbers, each of which opens the runs behind it (#3401).

const OFFERED = ["1h", "24h", "7d", "30d"] as const;
const PAIR = "grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-2";
const NOTHING = "Nothing ran in this time.";
const localDay = (at: string) => { const d = new Date(at); return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 10); };

/** Shows the runs behind a number: which ones, and in which order. */
export type ToRuns = (filters: Record<string, string>, sort?: string) => void;

interface Props {
  numbers: RunNumbers;
  at: string;
  period: string;
  toRuns: ToRuns;
}

function Totals({ numbers: { now, before, running, queued }, at, toRuns }: Props) {
  const share = now.runs ? `${formatShare(now.failed, now.runs)} of all` : undefined;
  return (
    <Figures>
      <Figure label="Runs" value={now.runs} before={before.runs} onOpen={now.runs ? () => toRuns({ when: at }) : undefined} />
      <Figure label="Failed" value={now.failed} before={before.failed} good="down" of={share} onOpen={now.failed ? () => toRuns({ when: at, result: "failed" }) : undefined} />
      <Figure label="Typical duration" value={now.usual_ms ?? null} before={before.usual_ms ?? null} good="down" words={["slower", "faster"]} format={sayDuration} none="No finished runs" of={now.most_ms && `19 of 20 took less than ${sayDuration(now.most_ms)}`} onOpen={now.usual_ms ? () => toRuns({ when: at }, "-took") : undefined} />
      <FigureCard label="Running now" shown={sayCount(running)} of={`${sayCount(queued)} waiting to start`} onOpen={running + queued ? () => toRuns({ show: "running" }) : undefined} />
    </Figures>
  );
}

function OverTime({ numbers: { steps }, period, toRuns }: Props) {
  const { moments, step } = momentsFrom(steps.map((s) => s.start));
  const total = (i: number) => steps[i]!.done + steps[i]!.skipped + steps[i]!.other + steps[i]!.failed;
  return (
    <Chart
      kind="bars"
      title="Runs"
      sub={`For each ${step}, by result`}
      moments={moments}
      step={step}
      period={period}
      series={[
        { name: "Done", tone: 1, values: steps.map((s) => s.done) },
        { name: "Skipped", tone: "warn", values: steps.map((s) => s.skipped) },
        { name: "Open, stopped or not approved", tone: "other", values: steps.map((s) => s.other) },
        { name: "Failed", tone: "error", values: steps.map((s) => s.failed) },
      ]}
      // The list can be narrowed to days, not to hours.
      open={step === "day" ? { label: (i) => `Show the ${sayCount(total(i))} runs`, run: (i) => { const day = localDay(steps[i]!.start); toRuns({ when: `${day}..${day}` }); } } : undefined}
    />
  );
}

const rowsOf = (parts: RunPart[], value: (p: RunPart) => number | undefined, note?: (p: RunPart) => string): BreakdownRow[] => parts.map((p) => ({ key: p.id, name: titleOf(p), value: value(p) ?? 0, note: note?.(p) }));

function Parts({ numbers: n, at, period, toRuns, onNavigate, schedules }: Props & { onNavigate: Navigate; schedules: string }) {
  const none = n.now.runs ? "No run failed in this time." : NOTHING;
  return (
    <>
      <div className={PAIR}>
        <Breakdown title="Failed most often" sub={period} first={5} none={none} rows={rowsOf(n.failed_most, (p) => p.failed, (p) => `of ${sayCount(p.runs ?? 0)} runs`)} onOpen={(r) => toRuns({ when: at, automation: r.key!, result: "failed" })} />
        <Breakdown title="Missed runs" sub="After an interruption, only the latest planned run starts. The earlier ones are counted here." first={5} none="No planned run was missed." rows={rowsOf(n.missed, (p) => p.missed, (p) => `of ${sayCount(p.planned ?? 0)} planned`)} onOpen={(r) => onNavigate(`${schedules}?as=list&f.automation=${encodeURIComponent(r.key!)}`)} />
      </div>
      <div className={PAIR}>
        <Breakdown title="Most runs" sub={period} first={5} none={NOTHING} rows={rowsOf(n.most_runs, (p) => p.runs, () => "")} onOpen={(r) => toRuns({ when: at, automation: r.key! })} />
        <Breakdown title="Took longest" sub="Usual time of one run" first={5} none={NOTHING} format={sayDuration} rows={rowsOf(n.longest, (p) => p.usual_ms, (p) => (p.longest_ms ? `longest ${sayDuration(p.longest_ms)}` : ""))} onOpen={(r) => toRuns({ when: at, automation: r.key! }, "-took")} />
      </div>
    </>
  );
}

const today = () => localDay(new Date().toISOString());
const since = (from: string, range: TimeRange) => (range.key === "1h" ? sayHour(new Date(from)) : sayDateAndHour(new Date(from)));

export function Charts({ currentPath, onNavigate, toRuns, schedules }: { currentPath: string; onNavigate: Navigate; toRuns: ToRuns; schedules: string }) {
  const { range, at, onRange } = useRange(currentPath, onNavigate, OFFERED, "7d");
  const { data, isError, refetch } = useRunNumbers(at, true);
  const period = sayRange(range, today());
  const shown = data && { numbers: data, at: countedIn(at, data), period, toRuns };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <TimeRangeControl ranges={OFFERED} value={range} onChange={onRange} />
      {!data && !isError && <Loading label="Loading the numbers" />}
      {!data && isError && <NotLoaded what="The numbers" still="The list shows all runs." onRetry={() => void refetch()} />}
      {data && isError && <Note tone="warn">The numbers could not be read again. These are from before.</Note>}
      {shown && (
        <>
          <p className="text-xs text-muted-foreground">Counted since {since(shown.numbers.from, range)}.</p>
          <Totals {...shown} />
          <OverTime {...shown} />
          <Parts {...shown} onNavigate={onNavigate} schedules={schedules} />
        </>
      )}
    </div>
  );
}
