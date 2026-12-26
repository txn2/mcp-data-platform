import type { UseQueryResult } from "@tanstack/react-query";

import type { SourceKind } from "@/api/admin/hooks/webhookList";
import type { WebhookSourceStatus, WebhookStatusOverview, WebhookVolumePoint } from "@/api/admin/types";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { Figure, Figures } from "@/components/ui/figure";
import { Note } from "@/components/ui/say";
import { formatCount, formatShare, formatTook } from "@/lib/chart";
import { momentsFrom, sayRange, type TimeRange } from "@/lib/chartTime";
import { today } from "@/pages/dashboard/address";
import { Counted, TWO } from "@/pages/dashboard/Numbers";
import { outcomeTitle } from "../words";
import { add, fateOf, orNone, perStep, startsOf, stepOf, sumBy, sumsOf, waitedOf, type Fate, type Sums, type Waited } from "./counts";

/** What the numbers are of, and where they lead. */
export interface CountsProps {
  data: WebhookStatusOverview;
  range: TimeRange;
  before: Pick<UseQueryResult<WebhookVolumePoint[] | null>, "data" | "isPending" | "isError">;
  /** One source, "" for all of them. */
  source: string;
  /** The kind of that one source. */
  kind?: SourceKind;
  onSource?: (source: string) => void;
  onRefused: (outcome?: string) => void;
}

/** What a source of each kind counts: only a mailbox refuses nothing, and only posted requests are timed. */
const COUNTED: Record<SourceKind, { accepted: string; refused?: boolean; lost?: boolean; timed?: boolean }> = {
  http: { accepted: "Accepted", refused: true, lost: true, timed: true },
  imap: { accepted: "Messages" },
  postgres: { accepted: "Stored", refused: true },
  form: { accepted: "Answers", refused: true, lost: true },
};
const countedOf = (kind: SourceKind = "http") => COUNTED[kind];

const UNMEASURED = "Response times are measured only for HTTP requests.";

function sayWaited(waited: Waited | null, alone: boolean): string | undefined {
  if (!waited) return undefined;
  const of = waited.more && !alone ? ` to ${waited.source}` : "";
  if (waited.count === 1) return "The only request";
  return `99th percentile${of}${waited.worst ? " in the slowest period" : ""}. Slowest request: ${formatTook(waited.slowest).replace(" ", "\u00a0")}`;
}

const sayShare = ({ accepted, refused, lost }: Sums) => (refused ? `${formatShare(refused, accepted + refused + lost)} of all requests` : undefined);

function CountFigures({ data, before, source, kind, onRefused, waited }: CountsProps & { waited: Waited | null }) {
  const now = sumsOf(data.volume);
  const was = before.data ? sumsOf(before.data) : null;
  // Until the time before is read, nothing is said about it.
  const earlier = (fate: keyof Sums) => (before.isPending || before.isError ? undefined : (was?.[fate] ?? null));
  const counted = countedOf(kind);
  return (
    <Figures>
      <Counted label={counted.accepted} value={now.accepted} before={earlier("accepted")} />
      {counted.refused && <Counted label="Rejected" value={now.refused} before={earlier("refused")} good="down" of={sayShare(now)} onOpen={() => onRefused()} />}
      {counted.lost && <Counted label="Could not be saved" value={now.lost} before={earlier("lost")} good="down" onOpen={() => onRefused()} />}
      {counted.timed && <Figure label="Response time" value={waited?.most ?? null} format={formatTook} none="No data" why={source ? "No requests were accepted." : UNMEASURED} of={sayWaited(waited, source !== "")} />}
    </Figures>
  );
}

const seriesOf = (kind?: SourceKind) => {
  const { accepted, refused, lost } = countedOf(kind);
  return [
    { name: accepted, fate: "accepted", tone: 1 } as const,
    ...(refused ? [{ name: "Rejected", fate: "refused", tone: "warn" } as const] : []),
    ...(lost ? [{ name: "Could not be saved", fate: "lost", tone: "error" } as const] : []),
  ];
};

function CameIn({ data, range, kind }: Pick<CountsProps, "data" | "range" | "kind">) {
  const step = stepOf(range);
  const starts = startsOf(data, step);
  const { moments, step: name } = momentsFrom(starts.map((at) => new Date(at).toISOString()));
  const valuesOf = (fate: Fate) => orNone(perStep(data.volume.filter((p) => fateOf(p.outcome) === fate), starts, step, (p) => p.count, add));
  return (
    <Chart
      kind="bars"
      title="Received events"
      sub={`Per ${name}${kind ? "" : ": requests, messages, rows and forms"}`}
      moments={moments}
      step={name}
      period={sayRange(range, today())}
      format={formatCount}
      series={seriesOf(kind).map(({ name: label, fate, tone }) => ({ name: label, tone, values: valuesOf(fate) }))}
    />
  );
}

function WaitedChart({ data, range, source, waited }: Pick<CountsProps, "data" | "range" | "source"> & { waited: Waited | null }) {
  const step = stepOf(range);
  const starts = startsOf(data, step);
  const { moments, step: name } = momentsFrom(starts.map((at) => new Date(at).toISOString()));
  const points = data.history.ack.filter((p) => p.source === waited?.source);
  const valuesOf = (of: "p50_ms" | "p99_ms") => perStep(points, starts, step, (p) => p[of], Math.max);
  return (
    <Chart
      kind="lines"
      title="Response times"
      sub={`HTTP requests${waited?.more && !source ? `. ${waited.source}, the source with the most requests` : ""}`}
      moments={moments}
      step={name}
      period={sayRange(range, today())}
      format={formatTook}
      nothing={{ word: "no data", some: "Gaps mean that no requests were received.", all: "No HTTP requests were accepted in this period." }}
      series={[{ name: "Median", tone: 1, values: valuesOf("p50_ms"), overall: waited?.half ?? null }, { name: "99th percentile", tone: 2, values: valuesOf("p99_ms"), overall: waited?.most ?? null }]}
    />
  );
}

const isRefusal = (p: WebhookVolumePoint) => fateOf(p.outcome) === "refused" || fateOf(p.outcome) === "lost";

function Reasons({ data, range, onRefused }: CountsProps) {
  const rows = sumBy(data.volume.filter(isRefusal), (p) => p.outcome, (p) => p.count).map((r) => ({ ...r, name: outcomeTitle(r.key) }));
  return <Breakdown title="Reasons for rejected and unsaved requests" sub={sayRange(range, today())} rows={rows} none="No rejected requests in this period." onOpen={(row) => onRefused(row.key)} />;
}

function BySource({ data, range, onSource }: CountsProps) {
  const rows = sumBy(data.volume.filter((p) => p.outcome === "accepted"), (p) => p.source, (p) => p.count).map((r) => ({ ...r, name: r.key }));
  return <Breakdown title="Accepted events by source" sub={sayRange(range, today())} rows={rows} none="No events in this period." onOpen={onSource && ((row) => onSource(row.key!))} />;
}

const Shares = (props: CountsProps) => (
  <div className={props.source ? "grid gap-3" : TWO}>
    <Reasons {...props} />
    {!props.source && <BySource {...props} />}
  </div>
);

const SaysOff = ({ source }: { source?: WebhookSourceStatus }) => (source && !source.enabled ? <Note title={`${source.name} is turned off.`}>No events are received.</Note> : null);

/** What came in over a time, what was refused, and how long senders waited: of every source, or of one. */
export function Counts(props: CountsProps) {
  const { data, range, source } = props;
  const waited = waitedOf(data, range);
  const one = data.sources.find((s) => s.name === source);
  const kind = props.kind ?? one?.input;
  const { timed, refused } = countedOf(kind);
  return (
    <>
      {!props.kind && <SaysOff source={one} />}
      <CountFigures {...props} kind={kind} waited={waited} />
      <div className={timed ? TWO : "grid gap-3"}>
        <CameIn data={data} range={range} kind={kind} />
        {timed && <WaitedChart data={data} range={range} source={source} waited={waited} />}
      </div>
      {refused && !props.kind && <Shares {...props} />}
      {(!kind || kind === "http") && <p className="text-xs text-muted-foreground">Only responses sent by this portal are counted. Requests that were answered before they reached the portal, for example by a load balancer during a restart, are not included. Data is kept for 14 days.</p>}
    </>
  );
}

