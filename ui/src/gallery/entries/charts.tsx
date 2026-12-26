import { useEffect, useState, type ReactNode } from "react";
import { Globe, SquareCheck, Zap } from "lucide-react";

import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { WeekChart } from "@/components/ui/chart-week";
import { Capacity, Figure, Figures, Meter } from "@/components/ui/figure";
import { TimeTable, TimeTableKey, type TimeRow } from "@/components/ui/time-table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { byteTicks, formatBytesAxis, formatCount, formatShare, formatTook, total, type ChartMoment, type Measured } from "@/lib/chart";
import { dayAfter, daysBetween, sayRange, type TimeRange } from "@/lib/chartTime";
import { formatBytes } from "@/lib/format";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const TODAY = "2026-12-22";
const GB = 1024 ** 3;

/** The same number for the same day and series each time, between 0 and 1. */
const chance = (i: number, seed: number) => {
  const x = Math.sin(i * 12.9898 + seed * 78.233) * 43758.5453;
  return x - Math.floor(x);
};

const dayMoments = (count: number, missing: number[] = []): ChartMoment[] =>
  Array.from({ length: count }, (_, i) => {
    const day = dayAfter(TODAY, i - count + 1);
    const say = (o: Intl.DateTimeFormatOptions) => new Date(`${day}T12:00:00Z`).toLocaleDateString("en-US", { timeZone: "UTC", month: "short", day: "numeric", ...o });
    return { key: day, short: say({}), name: say({ weekday: "long", month: "long" }), missing: missing.includes(i), open: i === count - 1 };
  });

const counts = (moments: ChartMoment[], usual: number, seed: number): Measured[] =>
  moments.map((m, i) => (m.missing ? null : Math.round(usual * (0.7 + chance(moments.length - i, seed) * 0.6) * (m.open ? 0.8 : 1))));

const requests = (moments: ChartMoment[]) => [
  { name: "Answered", tone: 1, values: counts(moments, 4100, 1) },
  { name: "Sent on", tone: "other", values: counts(moments, 260, 2) },
  { name: "Not found", tone: "warn", values: counts(moments, 190, 3) },
  { name: "Went wrong", tone: "error", values: counts(moments, 14, 4) },
] as const;

const waits = (moments: ChartMoment[], ran = true) => [
  { name: "Half waited less than", tone: 1, values: ran ? counts(moments, 42, 5) : moments.map(() => null), overall: ran ? 44 : null },
  { name: "19 of 20 waited less than", tone: 2, values: ran ? counts(moments, 210, 6) : moments.map(() => null), overall: ran ? 216 : null },
  { name: "99 of 100 waited less than", tone: 3, values: ran ? counts(moments, 840, 7) : moments.map(() => null), overall: ran ? 870 : null },
] as const;

const PAGES = [["/", 11_900], ["/stores", 6_890], ["/stores/harbor-street", 4_070], ["/map", 2_820], ["/holidays", 1_880], ["/contact", 940], ["/img/logo.png", 630]] as const;

const callsOf = (n: number) => (n === 1 ? "1 call" : `${formatCount(n)} calls`);

const week = (gap: boolean): (Measured | undefined)[] =>
  Array.from({ length: 168 }, (_, i) => {
    const day = Math.floor(i / 24);
    const hour = i % 24;
    if (gap && (day === 4 || day === 5)) return null;
    if (day === 1 && hour > 16) return undefined;
    if (hour < 6 || hour > 20) return 0;
    return Math.round(80 * Math.sin(((hour - 5) / 16) * Math.PI) * (day > 4 ? 0.12 : 1) * (0.8 + chance(i, 3) * 0.4));
  });

const noop = () => {};
const Wide = ({ children }: { children: ReactNode }) => <div className="grid w-full grid-cols-[minmax(0,1fr)] items-start gap-3.5">{children}</div>;
const Pair = ({ children }: { children: ReactNode }) => <div className="grid w-full grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-2">{children}</div>;

/** A page of figures as they stand together: one time for all of them. */
function Page() {
  const [range, setRange] = useState<TimeRange>({ key: "7d" });
  const [loading, setLoading] = useState(false);
  const [opened, setOpened] = useState("");
  const days = range.key === "own" ? daysBetween(range.from, range.to) : range.key === "30d" ? 30 : 7;
  const moments = dayMoments(days);
  const series = requests(moments);
  const all = moments.map((_, i) => total(series.map((s) => s.values[i])));
  const period = sayRange(range, TODAY);
  const change = (next: TimeRange) => {
    setRange(next);
    setLoading(true);
  };
  useEffect(() => {
    if (!loading) return;
    const wait = setTimeout(() => setLoading(false), 400);
    return () => clearTimeout(wait);
  }, [loading]);
  const wrong = total(series[3].values);
  return (
    <Wide>
      <TimeRangeControl ranges={["7d", "30d"]} value={range} onChange={change} today={TODAY} />
      <Figures>
        <Figure label="Requests" value={total(all)} before={Math.round(total(all) * 1.01)} loading={loading} onOpen={() => setOpened("the requests")} />
        <Figure label="Usual waiting time" value={44} before={47} format={formatTook} good="down" words={["slower", "faster"]} loading={loading} />
        <Figure label="Went wrong here" value={wrong} before={Math.round(wrong * 0.8)} good="down" of={`${formatShare(wrong, total(all))} of all`} loading={loading} />
        <Figure label="From memory" value={71} before={71} format={(n) => `${n}%`} loading={loading} />
      </Figures>
      <Pair>
        <Chart
          title="Requests" sub="For each day, by answer" kind="bars" moments={moments} series={series} period={period} loading={loading}
          open={{ label: (i) => `Show the ${formatCount(all[i]!)} requests`, run: (i) => setOpened(`the requests of ${moments[i]!.name}`) }}
        />
        <Chart title="How long people waited" sub="For each day" kind="lines" moments={moments} series={waits(moments)} period={period} format={formatTook} loading={loading} />
      </Pair>
      <p role="status" data-opened className="text-muted-foreground empty:hidden">{opened && `This would open ${opened}.`}</p>
    </Wide>
  );
}

/** Fails once more when tried again, then loads. */
function Failing() {
  const [state, setState] = useState<"failed" | "loading" | "there">("failed");
  const [tries, setTries] = useState(0);
  const retry = () => {
    setState("loading");
    setTries(tries + 1);
    setTimeout(() => setState(tries === 0 ? "failed" : "there"), 500);
  };
  const moments = dayMoments(7);
  return (
    <Chart title="Requests that failed to load" sub="For each day" kind="bars" moments={moments} series={[{ name: "Requests", tone: 1, values: counts(moments, 900, 9) }]} period="Last 7 days" loading={state === "loading"} failed={state === "failed"} onRetry={retry} />
  );
}

const gapDays = dayMoments(14, [9, 10]);
const quiet = dayMoments(7).map((m, i) => ({ m, v: i === 3 ? 0 : i % 2 ? 2 : 1 }));
const grown = dayMoments(30);
const size = (now: number, seed: number) => grown.map((_, i) => now * GB * (0.97 + i * 0.001 + chance(i, seed) * 0.0005));

const TIME_ROWS: TimeRow[] = [
  { id: "work", label: "Work", icon: SquareCheck, places: [{ column: 0, changes: 1, says: "Work, Dec 16: 1 change" }, { column: 5, changes: 12, says: "Work, Dec 21: 12 changes" }] },
  { id: "sites", label: "Sites", icon: Globe, places: [{ column: 4, changes: 1, rolledBack: 1, says: "Sites, Dec 20: 1 change, 1 time rolled back" }] },
  { id: "runs", label: "Automations", short: "Autom.", icon: Zap, places: [{ column: 2, changes: 1, runs: 24, says: "Automations, Dec 18: 1 change, 24 runs" }, { column: 6, changes: 0, runs: 1200, failed: 3, says: "Automations, Dec 22: 1,200 runs, 3 failed" }] },
];

function WhatHappened() {
  const [chosen, setChosen] = useState<{ row: string; column: number } | null>(null);
  // A page draws the newest that fit, each as wide as a finger.
  const from = useIsMobile() ? 2 : 0;
  const columns = Array.from({ length: 7 - from }, (_, i) => ({ id: `d${i + from}`, label: `Dec ${16 + i + from}`, says: `Dec ${16 + i + from}`, now: i + from === 6 }));
  const rows = TIME_ROWS.map((r) => ({ ...r, places: r.places.filter((p) => p.column >= from).map((p) => ({ ...p, column: p.column - from })) }));
  return <div className="grid w-full gap-2"><TimeTable caption="What happened, by day" columns={columns} rows={rows} every={2} chosen={chosen} onChoose={(row, column) => setChosen({ row, column })} onCloser={() => setChosen(null)} /><TimeTableKey /></div>;
}

export const charts: GalleryEntry = {
  id: "charts",
  title: "Charts and figures",
  covers: ["chart", "chart-plot", "chart-week", "chart-breakdown", "chart-range", "figure", "time-table"],
  use: "Figures for what people ask first, at most four beside each other. Bars for parts of a whole over time, lines for a level that goes up and down, a breakdown for which ones, a week by hour for when. The time stands once, above all of them.",
  avoid: "For fewer than three moments write the numbers. Never two scales in one chart, never a circle cut in pieces, and no small line inside a figure.",
  specimens: [
    { name: "What happened, by kind and day", show: () => <WhatHappened /> },
    { name: "A page", show: () => <Page /> },
    {
      name: "Figures",
      show: () => (
        <Figures className="w-full">
          <Figure label="Calls" value={2611} before={2331} onOpen={noop} />
          <Figure label="Failed" value={9} before={2} good="down" of="0.3% of all" />
          <Figure label="Nothing before" value={12} before={0} />
          <Figure label="Not compared" value={39} before={41} incomplete />
          <Figure label="Newest" value={1} format={() => "1 minute ago"} of="It usually comes every minute" />
          <Figure label="None at all" value={0} before={0} />
          <Figure label="Usual time" value={null} none="Nothing to time" why="Nobody asked for a page." />
          <Figure label="People" value={null} why="It is counted from today on." />
          <Figure label="Very many" value={1_240_000_000} before={100} />
          <Figure label={LONG_NAME} value={9_999_999} before={9_100_000} good="up" />
          <Figure label="Loading" value={null} loading />
          <Figure label="Failed to load" value={null} failed onRetry={noop} />
        </Figures>
      ),
    },
    {
      name: "Bars",
      show: () => (
        <Pair>
          <Chart title="Not measured for two days" sub="For each day, by answer" kind="bars" moments={gapDays} series={requests(gapDays)} period="Last 14 days" missingWhy="This portal was being updated." />
          <Chart title="Few, and a day of none" sub="For each day" kind="bars" moments={quiet.map((q) => q.m)} series={[{ name: "Calls", tone: 1, values: quiet.map((q) => q.v) }]} period="Last 7 days" />
          <Chart title="90 days" sub="For each day, by answer" kind="bars" moments={dayMoments(90)} series={requests(dayMoments(90))} period="Last 90 days" />
          <Chart title={LONG_NAME} sub="Huge numbers, one day" kind="bars" moments={dayMoments(1)} series={[{ name: LONG_WORD, tone: 1, values: [1_480_000_000] }, { name: "Went wrong", tone: "error", values: [310_000_000] }]} period="Today" />
        </Pair>
      ),
    },
    {
      name: "Lines",
      show: () => (
        <Pair>
          <Chart title="How long it took" sub="A gap is a gap, not a zero" kind="lines" moments={gapDays} series={waits(gapDays)} period="Last 14 days" format={formatTook} missingWhy="This portal was being updated." />
          <Chart title="Nothing to time" sub="For each day" kind="lines" moments={dayMoments(7)} series={waits(dayMoments(7), false)} period="Last 7 days" format={formatTook} nothing={{ word: "nothing to time", all: "Nobody asked for a page in this time." }} />
          <Chart
            title="How storage grew" sub="At the end of each day" kind="lines" moments={grown} period="Now" format={formatBytes} axis={formatBytesAxis} scale={byteTicks} limit={{ value: 430 * GB, label: "Limit: 430 GB" }} height={210}
            series={[{ name: "All together", tone: 1, values: size(371, 1), overall: 371 * GB }, { name: "Assets", tone: 2, values: size(212, 2), overall: 212 * GB }, { name: "Resources", tone: 3, values: size(118, 3), overall: 118 * GB }]}
          />
          <Chart title="No moments at all" kind="lines" moments={[]} series={waits([])} period="Last 7 days" format={formatTook} />
        </Pair>
      ),
    },
    {
      name: "A breakdown",
      show: () => (
        <Pair>
          <Breakdown title="Most asked for" sub="Last 7 days" rows={PAGES.map(([name, value]) => ({ name, value }))} whole={31_323} none="Nobody asked for a page in this time." onOpen={noop} />
          <Breakdown title="Long names" sub="Now" format={formatBytes} rows={[{ name: LONG_NAME, value: 212 * GB, note: "57.1%, 1.6 GB more" }, { name: LONG_WORD, value: 118 * GB }, { name: "Sites", value: 41 }]} none="Nothing is stored yet." />
          <Breakdown title="None" sub="Last 7 days" rows={[]} none="Nothing was refused in this time." />
          <Breakdown title="Many" sub="Last 7 days" rows={Array.from({ length: 46 }, (_, i) => ({ name: `Tool ${i + 1}`, value: Math.round(3000 / (i + 1.4)) }))} none="Nothing was called in this time." onOpen={noop} />
          <Breakdown title="With the rest summed up" sub="Last 7 days" by={<p className="text-xs text-muted-foreground">By number of calls. The last row leads nowhere.</p>} rows={[{ name: "Search", value: 412 }, { name: "Run a query", value: 230 }, { name: "176 other tools", value: 96, rest: true }]} none="Nothing was called in this time." onOpen={noop} />
        </Pair>
      ),
    },
    {
      name: "A week by hour",
      show: () => (
        <Pair>
          <WeekChart title="When it is used" sub="Calls by day and hour" period="Last 7 days" values={week(false)} format={callsOf} onOpen={noop} />
          <WeekChart title="With two days not measured" sub="Calls by day and hour" period="Last 7 days" values={week(true)} format={callsOf} />
        </Pair>
      ),
    },
    {
      name: "How full something is",
      show: () => (
        <Pair>
          <Capacity title="Used now" used={371.2 * GB} limit={430 * GB} over="New files are refused." told="Administrators are told at 80%." outlook="As it grew in these 7 days, it is full around May 13, 2027." />
          <Capacity title="Little used" used={2 * GB} limit={430 * GB} over="New files are refused." />
          <Capacity title="Over the limit" used={431 * GB} limit={430 * GB} over="New files are refused." told="Administrators are told at 80%." />
          <Capacity title="Without a limit" used={0} limit={null} over="" />
          <div className="grid gap-1"><p>The bar alone, beside words that say the same: 951 MB of 1 GB</p><Meter label="Memory" percent={93} tone="error" says="951 MB of 1 GB" /></div>
        </Pair>
      ),
    },
    {
      name: "Loading and failed",
      show: () => (
        <Pair>
          <Chart title="Requests that load" sub="For each day" kind="bars" moments={[]} series={[]} period="Last 7 days" loading />
          <Failing />
        </Pair>
      ),
    },
    {
      name: "In a box the page has drawn",
      show: () => <Wide><Chart bare title="Activity" kind="bars" moments={dayMoments(7)} series={requests(dayMoments(7))} period="Last 7 days" /></Wide>,
    },
    {
      name: "The time, with days missing",
      show: () => <TimeRangeControl ranges={["1h", "24h", "7d", "30d"]} value={{ key: "own", from: "2026-12-09", to: "2026-12-15" }} onChange={noop} today={TODAY} keeps={30} compared={<b>2 of 7 days were not measured, so nothing is compared.</b>} />,
    },
  ],
};
