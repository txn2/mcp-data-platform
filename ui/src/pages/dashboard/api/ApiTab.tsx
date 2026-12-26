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

const NOTHING = "Nothing was sent in this time.";
/** The share of failures above which a figure is marked. */
const MANY = 0.05;

const ALL: Shape = {
  figures: ["Requests to connected APIs", "Error rate", "Server errors from connected APIs", "Requests that came in"],
  rows: [{ titles: ["Requests", "Top connections"], height: 250 }, { titles: ["By Persona", "Usage Rhythm"], height: 220 }],
};
const ONE: Shape = {
  figures: ["Requests to connected APIs", "Error rate", "Server errors from connected APIs", "Half were answered in", "19 of 20 were answered in", "99 of 100 were answered in"],
  rows: [{ titles: ["Requests", "How long answers took"], height: 250 }],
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

const TIMES: [label: string, key: keyof ApiTimes][] = [["Half were answered in", "half_ms"], ["19 of 20 were answered in", "p95_ms"], ["99 of 100 were answered in", "p99_ms"]];

function Totals({ data, one }: { data: ApiActivity; one: boolean }) {
  const { now, before } = data;
  const incomplete = hasGaps(data);
  const rate = rateOf(now);
  const then = (key: keyof ApiTimes | "requests" | "failed_there" | "came_in") => before?.[key] ?? null;
  return (
    <Figures>
      <Counted incomplete={incomplete} label="Requests to connected APIs" value={now.requests} before={then("requests")} of={!one && "Sent by the platform"} />
      <Figure
        incomplete={incomplete} label="Error rate" value={rate} before={rateOf(before)} good="down" words={["higher", "lower"]} format={share} none="Nothing yet" why="Nothing was sent."
        of={rate !== null && rate > MANY && <span className="inline-flex items-center gap-1 text-destructive"><TriangleAlert aria-hidden className="size-3.5" />More than 5 in 100</span>}
      />
      <Counted incomplete={incomplete} label="Server errors from connected APIs" value={now.failed_there} before={then("failed_there")} good="down" />
      {one
        ? TIMES.map(([label, key]) => <Figure key={key} incomplete={incomplete} label={label} value={now[key] ?? null} before={then(key)} good="down" words={["slower", "faster"]} format={formatTook} none="Nothing to time" why="Nothing was sent." />)
        : <Counted incomplete={incomplete} label="Requests that came in" value={now.came_in ?? 0} before={then("came_in")} of="From programs that use the platform to reach an API" />}
    </Figures>
  );
}

function Requests({ data: { steps }, period }: ApiPart) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const of = (key: keyof Answers) => steps.map((s) => (s.measured ? s[key] : null));
  return (
    <Chart
      title="Requests" sub={`${forEach(step)}, by answer`} kind="bars" step={step} period={period}
      moments={moments.map((m, i) => ({ ...m, missing: !steps[i]!.measured }))}
      missingWhy="The metrics server has no numbers for this time."
      nothing={{ word: "no requests", all: NOTHING }}
      series={[
        { name: "Answered", tone: 1, values: of("answered") },
        { name: "Refused", tone: "warn", values: of("refused") },
        { name: "No answer", tone: "other", values: of("no_answer") },
        { name: "Failed there", tone: "error", values: of("failed_there") },
      ]}
    />
  );
}

function AnswerTimes({ data: { steps, now }, period }: ApiPart) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  const line = (name: string, tone: 1 | 2 | 3, key: keyof ApiTimes) => ({ name, tone, values: steps.map((s) => (s.measured ? (s[key] ?? null) : null)), overall: now[key] ?? null });
  return (
    <Chart
      title="How long answers took" sub={forEach(step)} kind="lines" step={step} period={period} format={formatTook}
      moments={moments.map((m, i) => ({ ...m, missing: !steps[i]!.measured }))}
      nothing={{ word: "nothing to time", all: NOTHING }}
      series={[line("Half took less than", 1, "half_ms"), line("19 of 20 took less than", 2, "p95_ms"), line("99 of 100 took less than", 3, "p99_ms")]}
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
      none={now.requests > 0 ? "No request failed in this time." : NOTHING}
      by={<ShowAs label="Order the connections by" value={by} onChange={setBy} options={[{ value: "all", label: "Most requests" }, { value: "failed", label: "Most failed" }]} />}
    />
  );
}

function Personas({ data, data: { personas, connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(personas.map((p) => ({ key: p.name, name: p.name || "Not known", value: p.requests, rest: !p.name })));
  return <Breakdown title="By Persona" sub={`Who caused the requests, ${mid(period)}`} rows={rows} whole={now.requests} none={NOTHING} onOpen={(r) => onNavigate(eventsPath(countedIn(at, data), { event: "apigateway_invoke", persona: r.key, con: connection?.name }))} />;
}

function Rhythm() {
  const { data, isPending, isError, refetch } = useRhythm("came_in");
  return <WeekChart title="Usage Rhythm" sub="Requests that came in, by day and hour. Always the last 7 days." period="Last 7 days" loading={isPending} failed={isError} onRetry={() => void refetch()} format={(n) => plural(n, "request")} values={byWeek(data?.hours)} />;
}

const KEYS: Record<string, string> = { other: "Not in the API catalog", "not-measured": "Not known: sent before it was counted" };
export const endpointName = (e: Pick<ApiEndpoint, "key" | "operation">) => KEYS[e.key] ?? e.key;

function Endpoints({ data: { endpoints = [], connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(endpoints.map((e) => ({ key: e.key, name: endpointName(e), value: e.requests, note: `${formatShare(e.requests, now.requests)}, ${failedShare(e)}`, rest: e.key in KEYS })));
  return <Breakdown title="Top endpoints" sub={period} first={8} rows={rows} none={NOTHING} onOpen={(r) => onNavigate(apiPath(at, connection!.name, r.key))} />;
}

const ANSWERS: [key: keyof Answers, name: string][] = [
  ["answered", "Answered (200 to 399)"],
  ["refused", "Refused (400 to 499)"],
  ["failed_there", "Failed there (500 to 599)"],
  ["no_answer", "No answer in time, or no connection"],
];

const callerName = ({ kind, name }: ApiCaller) => ({ key: `${name} (API key)`, people: "People who signed in", script: "Scripts", unknown: "Not known" })[kind];

function WhoAsked({ data, data: { callers = [], connection, now }, at, period, onNavigate }: ApiPart) {
  const rows = ranked(callers.map((c) => ({ key: c.name || c.kind, name: callerName(c), value: c.requests, rest: c.kind !== "key" })));
  return <Breakdown title="Who asked" sub={`Each API key, and people together, ${mid(period)}`} rows={rows} whole={now.requests} none={NOTHING} onOpen={(r) => onNavigate(eventsPath(countedIn(at, data), { key: r.key, con: connection?.name }))} />;
}

const Rates = ({ data: { now }, period }: ApiPart) => <Breakdown title="Answers" sub={period} rows={ranked(ANSWERS.map(([key, name]) => ({ key, name, value: now[key] })))} none={NOTHING} />;

function OneConnection(part: ApiPart & { endpoint?: string }) {
  const { connection, now } = part.data;
  return (
    <>
      {connection?.gone && <Note tone="warn" title={`This connection was deleted${connection.gone_at ? ` ${sayWhen(new Date(connection.gone_at))}` : ""}.`}>The numbers are of the time before.</Note>}
      {now.requests === 0 && <p role="status"><b className="font-semibold">No requests in this time.</b> Choose a longer time to look further back.</p>}
      <Totals data={part.data} one />
      <div className={TWO}><Requests {...part} /><AnswerTimes {...part} /></div>
      <div className={TWO}>{part.endpoint ? <><Rates {...part} /><WhoAsked {...part} /></> : <><Endpoints {...part} /><Personas {...part} /></>}</div>
    </>
  );
}

function Everything(part: ApiPart) {
  if (part.data.now.requests === 0 && (part.data.connections ?? []).length === 0) return <Say icon={Plug} title="No request was sent to an API yet">When someone uses a connection to an API, its requests are counted here.</Say>;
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

const Lost = ({ name }: { name: string }) => <Say icon={BarChart3} title={`There is no connection named “${name}”`}>It may have been renamed. Choose another one above.</Say>;

/** Requests to connected APIs: all, those of one connection, and those of one endpoint (#3436). */
export function ApiTab({ place: { range, at, connection, endpoint }, onNavigate }: TabProps) {
  const read = useApiActivity(at, connection, endpoint);
  const period = sayRange(range, today());
  const lost = connection !== undefined && (read.error as { status?: number } | null)?.status === 404;
  if (read.data?.metrics === "off") return <NoMetrics what="Numbers about API requests" />;
  return (
    <>
      <Trail at={at} connection={connection} {...sayEndpoint(endpoint, read.data)} of={lost ? undefined : read.data?.connection} onNavigate={onNavigate} />
      {lost ? <Lost name={connection} /> : (
        <Numbers read={read} what="The numbers of the requests" shape={connection ? ONE : ALL} still="They come from a metrics server. The other tabs still work.">
          {(data) => (connection ? <OneConnection data={data} at={at} period={period} endpoint={endpoint} onNavigate={onNavigate} /> : <Everything data={data} at={at} period={period} onNavigate={onNavigate} />)}
        </Numbers>
      )}
    </>
  );
}
