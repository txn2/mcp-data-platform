import * as React from "react";
import { BarChart3, Plug, TriangleAlert } from "lucide-react";

import { useApiActivity, useRhythm, type Answers, type ApiActivity, type ApiCaller, type ApiEndpoint, type ApiTimes } from "@/api/admin/hooks/dashboard";
import { Breakdown, type BreakdownRow } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { WeekChart } from "@/components/ui/chart-week";
import { ShowAs } from "@/components/ui/document-parts";
import { Figure, Figures } from "@/components/ui/figure";
import { Note, Say } from "@/components/ui/say";
import { formatShare, formatTook } from "@/lib/chart";
import { forEach, momentsFrom, sayRange } from "@/lib/chartTime";
import { plural, sayWhen } from "@/lib/values";
import { apiPath, countedIn, eventsPath, today, mid } from "../address";
import type { TabProps } from "../DashboardPage";
import { NoMetrics } from "../NoMetrics";
import { Counted, Numbers, TWO, type Shape } from "../Numbers";
import { byWeek } from "../week";
import { Trail } from "./Trail";

const NOTHING = "No requests in this period.";
/** The share of failures above which a figure is marked. */
const MANY = 0.05;

const ALL: Shape = {
  figures: ["Requests to connected APIs", "Error rate", "Server errors from connected APIs", "Incoming requests"],
  rows: [{ titles: ["Requests", "Top connections"], height: 250 }, { titles: ["By Persona", "Usage by Time"], height: 220 }],
};
const ONE: Shape = {
  figures: ["Requests to connected APIs", "Error rate", "Server errors from connected APIs", "Median response time", "95th percentile", "99th percentile"],
  rows: [{ titles: ["Requests", "Response times"], height: 250 }],
};

const failedOf = (a: Answers) => a.refused + a.failed_there + a.no_answer;
const rateOf = (a: Answers | undefined) => (a && a.requests > 0 ? failedOf(a) / a.requests : null);
const share = (n: number) => formatShare(n, 1);
const failedShare = (a: Answers) => (failedOf(a) > 0 ? `${formatShare(failedOf(a), a.requests)} failed` : "none failed");

interface ApiPart {
  data: ApiActivity;
  at: string;
  period: string;
  onNavigate: (path: string) => void;
}

/** Some of the time was not measured, so it is not compared with the time before. */
const hasGaps = ({ steps }: ApiActivity) => steps.some((s) => !s.measured);

const TIMES: [label: string, key: keyof ApiTimes][] = [["Median response time", "half_ms"], ["95th percentile", "p95_ms"], ["99th percentile", "p99_ms"]];

function Totals({ data, one }: { data: ApiActivity; one: boolean }) {
  const { now, before } = data;
  const incomplete = hasGaps(data);
  const rate = rateOf(now);
  const then = (key: keyof ApiTimes | "requests" | "failed_there" | "came_in") => before?.[key] ?? null;
  return (
    <Figures>
      <Counted incomplete={incomplete} label="Requests to connected APIs" value={now.requests} before={then("requests")} of={!one && "Sent by the platform"} />
      <Figure
        incomplete={incomplete} label="Error rate" value={rate} before={rateOf(before)} good="down" words={["higher", "lower"]} format={share} none="No data" why="No requests were sent."
        of={rate !== null && rate > MANY && <span className="inline-flex items-center gap-1 text-destructive"><TriangleAlert aria-hidden className="size-3.5" />More than 5%</span>}
      />
      <Counted incomplete={incomplete} label="Server errors from connected APIs" value={now.failed_there} before={then("failed_there")} good="down" />
      {one
        ? TIMES.map(([label, key]) => <Figure key={key} incomplete={incomplete} label={label} value={now[key] ?? null} before={then(key)} good="down" words={["slower", "faster"]} format={formatTook} none="No data" why="No requests were sent." />)
        : <Counted incomplete={incomplete} label="Incoming requests" value={now.came_in ?? 0} before={then("came_in")} of="From programs that access an API through the platform" />}
    </Figures>
  );
}

function Requests({ data: { steps }, period }: ApiPart) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const of = (key: keyof Answers) => steps.map((s) => (s.measured ? s[key] : null));
  return (
    <Chart
      title="Requests" sub={`${forEach(step)}, by result`} kind="bars" step={step} period={period}
      moments={moments.map((m, i) => ({ ...m, missing: !steps[i]!.measured }))}
      missingWhy="The metrics server has no data for this period."
      nothing={{ word: "no requests", all: NOTHING }}
      series={[
        { name: "Successful", tone: 1, values: of("answered") },
        { name: "Client error", tone: "warn", values: of("refused") },
        { name: "No response", tone: "other", values: of("no_answer") },
        { name: "Server error", tone: "error", values: of("failed_there") },
      ]}
    />
  );
}

function AnswerTimes({ data: { steps, now }, period }: ApiPart) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const line = (name: string, tone: 1 | 2 | 3, key: keyof ApiTimes) => ({ name, tone, values: steps.map((s) => (s.measured ? (s[key] ?? null) : null)), overall: now[key] ?? null });
  return (
    <Chart
      title="Response times" sub={forEach(step)} kind="lines" step={step} period={period} format={formatTook}
      moments={moments.map((m, i) => ({ ...m, missing: !steps[i]!.measured }))}
      nothing={{ word: "no data", all: NOTHING }}
      series={[line("Median", 1, "half_ms"), line("95th percentile", 2, "p95_ms"), line("99th percentile", 3, "p99_ms")]}
    />
  );
}

const ranked = (rows: BreakdownRow[]) => rows.filter((r) => r.value > 0).sort((a, b) => b.value - a.value);

function Connections({ data: { connections = [], now }, at, period, onNavigate }: ApiPart) {
  const [by, setBy] = React.useState<"all" | "failed">("all");
  const rows = ranked(connections.map((c) => ({
    key: c.name,
    name: c.name,
    value: by === "all" ? c.requests : failedOf(c),
    note: by === "all" ? `${c.gone ? "Deleted. " : ""}${formatShare(c.requests, now.requests)}, ${failedShare(c)}` : `${formatShare(failedOf(c), c.requests)} of its requests`,
  })));
  return (
    <Breakdown
      title="Top connections" sub={period} first={8} rows={rows} onOpen={(r) => onNavigate(apiPath(at, r.key))}
      none={now.requests > 0 ? "No failed requests in this period." : NOTHING}
      by={<ShowAs label="Sort connections by" value={by} onChange={setBy} options={[{ value: "all", label: "Most requests" }, { value: "failed", label: "Most failures" }]} />}
    />
  );
}

function Personas({ data, data: { personas, connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(personas.map((p) => ({ key: p.name, name: p.name || "Unknown", value: p.requests, rest: !p.name })));
  return <Breakdown title="By Persona" sub={`Personas that sent requests, ${mid(period)}`} rows={rows} whole={now.requests} none={NOTHING} onOpen={(r) => onNavigate(eventsPath(countedIn(at, data), { event: "apigateway_invoke", persona: r.key, con: connection?.name }))} />;
}

function Rhythm() {
  const { data, isPending, isError, refetch } = useRhythm("came_in");
  return <WeekChart title="Usage by Time" sub="Incoming requests by day and hour in the last 7 days" period="Last 7 days" loading={isPending} failed={isError} onRetry={() => void refetch()} format={(n) => plural(n, "request")} values={byWeek(data?.hours)} />;
}

const KEYS: Record<string, string> = { other: "Not in the API catalog", "not-measured": "Unknown: sent before this data was recorded" };
export const endpointName = (e: Pick<ApiEndpoint, "key" | "operation">) => KEYS[e.key] ?? e.key;

function Endpoints({ data: { endpoints = [], connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(endpoints.map((e) => ({ key: e.key, name: endpointName(e), value: e.requests, note: `${formatShare(e.requests, now.requests)}, ${failedShare(e)}`, rest: e.key in KEYS })));
  return <Breakdown title="Top endpoints" sub={period} first={8} rows={rows} none={NOTHING} onOpen={(r) => onNavigate(apiPath(at, connection!.name, r.key))} />;
}

const ANSWERS: [key: keyof Answers, name: string][] = [
  ["answered", "Successful (200 to 399)"],
  ["refused", "Client error (400 to 499)"],
  ["failed_there", "Server error (500 to 599)"],
  ["no_answer", "Timeout or connection error"],
];

const callerName = ({ kind, name }: ApiCaller) => ({ key: `${name} (API key)`, people: "Signed-in people", script: "Scripts", unknown: "Unknown" })[kind];

function WhoAsked({ data, data: { callers = [], connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(callers.map((c) => ({ key: c.name || c.kind, name: callerName(c), value: c.requests, rest: c.kind !== "key" })));
  return <Breakdown title="Callers" sub={`By API key. Signed-in people are combined. ${mid(period)}`} rows={rows} whole={now.requests} none={NOTHING} onOpen={(r) => onNavigate(eventsPath(countedIn(at, data), { key: r.key, con: connection?.name }))} />;
}

const Rates = ({ data: { now }, period }: ApiPart) => <Breakdown title="Responses" sub={period} rows={ranked(ANSWERS.map(([key, name]) => ({ key, name, value: now[key] })))} none={NOTHING} />;

function OneConnection(part: ApiPart & { endpoint?: string }) {
  const { connection, now } = part.data;
  return (
    <>
      {connection?.gone && <Note tone="warn" title={`This connection was deleted${connection.gone_at ? ` ${sayWhen(new Date(connection.gone_at))}` : ""}.`}>The data is from before the deletion.</Note>}
      {now.requests === 0 && <p role="status"><b className="font-semibold">No requests in this period.</b> Choose a longer time to look further back.</p>}
      <Totals data={part.data} one />
      <div className={TWO}><Requests {...part} /><AnswerTimes {...part} /></div>
      <div className={TWO}>{part.endpoint ? <><Rates {...part} /><WhoAsked {...part} /></> : <><Endpoints {...part} /><Personas {...part} /></>}</div>
    </>
  );
}

function Everything(part: ApiPart) {
  if (part.data.now.requests === 0 && (part.data.connections ?? []).length === 0) return <Say icon={Plug} title="No API requests yet">Requests of API connections appear here.</Say>;
  return (
    <>
      <Totals data={part.data} one={false} />
      <div className={TWO}><Requests {...part} /><Connections {...part} /></div>
      <div className={TWO}><Personas {...part} /><Rhythm /></div>
    </>
  );
}

/** What an endpoint is called, and what finds its calls. */
function sayEndpoint(key: string | undefined, data: ApiActivity | undefined): { endpoint?: string; says?: string } {
  if (!key) return {};
  const shown = data?.endpoint;
  return { endpoint: endpointName(shown ?? { key }), says: shown?.operation ?? shown?.path };
}

const Lost = ({ name }: { name: string }) => <Say icon={BarChart3} title={`The connection “${name}” does not exist`}>The connection may have been renamed. Choose another connection above.</Say>;

/** Requests to connected APIs: all, those of one connection, and those of one endpoint (#3436). */
export function ApiTab({ place: { range, at, connection, endpoint }, onNavigate }: TabProps) {
  const read = useApiActivity(at, connection, endpoint);
  const period = sayRange(range, today());
  const lost = connection !== undefined && (read.error as { status?: number } | null)?.status === 404;
  if (read.data?.metrics === "off") return <NoMetrics what="Data about API requests" />;
  return (
    <>
      <Trail at={at} connection={connection} {...sayEndpoint(endpoint, read.data)} of={lost ? undefined : read.data?.connection} onNavigate={onNavigate} />
      {lost ? <Lost name={connection} /> : (
        <Numbers read={read} what="The request data" shape={connection ? ONE : ALL} still="This data comes from a metrics server. The other tabs still work.">
          {(data) => (connection ? <OneConnection data={data} at={at} period={period} endpoint={endpoint} onNavigate={onNavigate} /> : <Everything data={data} at={at} period={period} onNavigate={onNavigate} />)}
        </Numbers>
      )}
    </>
  );
}
