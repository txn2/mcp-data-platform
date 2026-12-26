import { History } from "lucide-react";

import { useActivitySummary, type ActivitySummary } from "@/api/portal/hooks/activitySummary";
import { useCallCounts } from "@/api/portal/hooks/calls";
import { Button } from "@/components/ui/button";
import { Breakdown, type BreakdownRow } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { Figure, Figures } from "@/components/ui/figure";
import { Say } from "@/components/ui/say";
import { formatShare, formatTook } from "@/lib/chart";
import { dayAfter, momentsFrom, sayRange, type TimeRange } from "@/lib/chartTime";
import { writeDays } from "@/lib/list";
import { plural, sayWhen } from "@/lib/values";
import { countedIn, dayOf, listPath, readRange, today, withRange, writeRange, type Filters } from "@/pages/dashboard/address";
import { Numbers, TWO, type Shape } from "@/pages/dashboard/Numbers";
import { MY_CALLS_ROUTE, myCallPath, mySessionPath } from "./routes";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const RANGES = ["1h", "24h", "7d", "30d"] as const;
const SHAPE: Shape = {
  figures: ["Calls", "Failed", "Usual time"],
  rows: [{ titles: ["Calls", "How long they took"], height: 250 }, { titles: ["Most used", "Took longest"], height: 220 }],
};

/** The same time for the list of calls. "7d" is whole days here and 168 hours there, so the days are named. */
function forList(range: TimeRange): string {
  const [, days] = /^(\d+)d$/.exec(range.key) ?? [];
  return days ? writeDays(dayAfter(today(), 1 - Number(days)), today())[0]! : writeRange(range);
}

/** How much the reader and their assistants use the platform, and whether it goes well (#3310). */
export function Overview({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const range = readRange(new URLSearchParams(currentPath.replace(/^[^?]*/, "").replace(/#.*$/, "")).get("at"));
  const at = writeRange(range);
  const read = useActivitySummary(at);
  const onRange = (next: TimeRange) => onNavigate(withRange(currentPath, next), { replace: true });
  const days = read.data?.retention_days;
  if (read.data?.ever === false) return <Never onNavigate={onNavigate} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <p className="text-muted-foreground">Each query, API request or tool that you or your assistants ran is one call.{days ? ` The numbers go back ${plural(days, "day")}.` : ""}</p>
      <TimeRangeControl ranges={RANGES} value={range} keeps={days || undefined} compared={read.data && !read.data.before ? "Nothing earlier is kept to compare with." : undefined} onChange={onRange} />
      <Numbers read={read} what="Your numbers" shape={SHAPE} still="Sessions and Calls still work.">
        {(data) => <Shown data={data} at={forList(range)} range={range} onRange={onRange} onNavigate={onNavigate} />}
      </Numbers>
    </div>
  );
}

const Never = ({ onNavigate }: { onNavigate: Navigate }) => (
  <Say icon={History} title="Nothing has run for you yet" actions={<Button type="button" onClick={() => onNavigate("/settings/connect")}>How to connect an assistant</Button>}>
    When you or an assistant ask the platform for something, it is counted here: each query, each API request and each tool.
  </Say>
);

interface PartProps {
  data: ActivitySummary;
  at: string;
  /** "Last 7 days" */
  period: string;
  /** Goes to the calls behind a number. Left out where the list of calls has none of them. */
  toCalls: (has: number, filters?: Filters, at?: string) => (() => void) | undefined;
}

function Shown({ data, at, range, onRange, onNavigate }: { data: ActivitySummary; at: string; range: TimeRange; onRange: (range: TimeRange) => void; onNavigate: Navigate }) {
  // The list holds queries and requests, and not every call that is counted here.
  const { filters = {} } = useCallCounts(at).data ?? {};
  const listed = (filter: string, value: string) => filters[filter]?.find((f) => f.value === value)?.count ?? 0;
  const inTools = (filters.tool ?? []).reduce((n, t) => n + t.count, 0);
  const toCalls: PartProps["toCalls"] = (has, more, when = countedIn(at, data)) => (has > 0 ? () => onNavigate(listPath(MY_CALLS_ROUTE, when, more ?? {})) : undefined);
  const part = { data, at, period: sayRange(range, today()), toCalls };
  return (
    <>
      {data.total.calls === 0 && <p role="status"><b>No calls in this time.</b>{" "}{range.key !== "30d" && <Button type="button" variant="link" className="px-0" onClick={() => onRange({ key: "30d" })}>Show 30 days</Button>}</p>}
      <Totals {...part} listed={{ all: inTools, failed: listed("result", "failed") }} />
      <div className={TWO}><Over {...part} any={inTools > 0} /><HowLong {...part} /></div>
      <div className={TWO}><MostUsed {...part} listed={(tool) => listed("tool", tool)} /><TookLongest {...part} onNavigate={onNavigate} /></div>
      {inTools > 0 && inTools < data.total.calls && <p className="text-xs text-muted-foreground">The Calls tab lists the queries and API requests among them, so it can show fewer.</p>}
    </>
  );
}

function Totals({ data: { total, before }, toCalls, listed }: PartProps & { listed: { all: number; failed: number } }) {
  return (
    <Figures>
      <Figure label="Calls" value={total.calls} before={before?.calls} onOpen={toCalls(listed.all)} />
      <Figure label="Failed" value={total.failed} before={before?.failed} good="down" of={total.calls > 0 && `${formatShare(total.failed, total.calls)} of all`} onOpen={toCalls(listed.failed, { result: "failed" })} />
      <Figure
        label="Usual time" value={total.median_ms} before={before ? before.median_ms : undefined} good="down" words={["slower", "faster"]} format={formatTook}
        none="Nothing to time" why="Nothing ran." of={total.p95_ms !== null && `19 of 20 took less than ${formatTook(total.p95_ms)}`}
      />
    </Figures>
  );
}

const NOTHING = "Nothing ran in this time.";

function Over({ data: { parts, step }, period, toCalls, any }: PartProps & { any: boolean }) {
  const { moments, step: name } = momentsFrom(parts.map((p) => p.from));
  // The list can be narrowed to days, not to hours.
  const open = step === "day" && any ? { label: () => "Show the queries and requests of this day", run: (i: number) => toCalls(1, undefined, dayOf(parts[i]!.from))?.() } : undefined;
  return (
    <Chart
      kind="bars" title="Calls" sub={`For each ${name}`} moments={moments} step={name} period={period} nothing={{ word: "no calls", all: NOTHING }} open={open}
      series={[{ name: "Worked", tone: 1, values: parts.map((p) => p.calls - p.failed) }, { name: "Failed", tone: "error", values: parts.map((p) => p.failed) }]}
    />
  );
}

function HowLong({ data: { parts, total }, period }: PartProps) {
  const { moments, step } = momentsFrom(parts.map((p) => p.from));
  return (
    <Chart
      kind="lines" title="How long they took" sub={`For each ${step}`} moments={moments} step={step} period={period} format={formatTook} nothing={{ word: "nothing to time", all: NOTHING }}
      series={[
        { name: "Half took less than", tone: 1, values: parts.map((p) => p.median_ms), overall: total.median_ms },
        { name: "19 of 20 took less than", tone: 2, values: parts.map((p) => p.p95_ms), overall: total.p95_ms },
      ]}
    />
  );
}

function MostUsed({ data: { tools, tool_count, total }, period, toCalls, listed }: PartProps & { listed: (tool: string) => number }) {
  const rows: BreakdownRow[] = tools.map((t) => ({ key: t.tool, name: t.title, value: t.calls, rest: listed(t.tool) === 0 }));
  const left = tool_count - tools.length;
  const others = total.calls - tools.reduce((n, t) => n + t.calls, 0);
  if (left > 0 && others > 0) rows.push({ key: "", name: plural(left, "other tool"), value: others, rest: true });
  return <Breakdown title="Most used" sub={period} whole={total.calls} first={9} rows={rows} none={NOTHING} onOpen={(row) => toCalls(1, { tool: row.key! })?.()} />;
}

function TookLongest({ data: { slowest }, period, onNavigate }: PartProps & { onNavigate: Navigate }) {
  const rows: BreakdownRow[] = slowest.map((s) => ({ key: s.event_id, name: s.purpose || s.title, value: s.duration_ms, note: sayWhen(new Date(s.at)), rest: !s.call_id && !s.session_id }));
  const open = (id?: string) => {
    const s = slowest.find((x) => x.event_id === id);
    if (s?.call_id) onNavigate(myCallPath(s.call_id));
    else if (s?.session_id) onNavigate(mySessionPath(s.session_id));
  };
  return <Breakdown title="Took longest" sub={period} first={5} rows={rows} format={formatTook} none={NOTHING} onOpen={(row) => open(row.key)} />;
}
