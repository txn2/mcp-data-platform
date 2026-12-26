import { useState } from "react";
import { Server } from "lucide-react";

import type { WebhookReplicaSpool, WebhookStatusOverview } from "@/api/admin/types";
import { useSourceTotal } from "@/api/admin/hooks/webhookList";
import { useWebhookNumbers } from "@/api/admin/hooks/webhookNumbers";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Capacity } from "@/components/ui/figure";
import { Note, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Fact, Facts } from "@/components/ui/values";
import { formatCount } from "@/lib/chart";
import { momentsFrom, sayRange, type TimeRange } from "@/lib/chartTime";
import { formatBytes } from "@/lib/format";
import { DURATION, sayQuantity } from "@/lib/quantity";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { today } from "@/pages/dashboard/address";
import { Numbers, TWO, type Shape } from "@/pages/dashboard/Numbers";
import { sayGap, sourceAt } from "../words";
import type { Place } from "./address";
import { add, orNone, perStep, startsOf, stepOf } from "./counts";
import { Time } from "./RequestsTab";

const SHAPE: Shape = { figures: [], rows: [{ titles: ["Received and saved", "Waiting events"], height: 250 }, { titles: ["File creation time", "Storage by source"], height: 220 }] };
const FEW = 6;
const SHARE_BAD = 0.25;
const FULL_BAD = 0.5;
const TRIES_BAD = 3;
const LATE = 0.6;

const waitedFor = ({ oldest_at: at }: WebhookReplicaSpool) => (at ? Date.now() - Date.parse(at) : 0);

function wordOf(s: WebhookReplicaSpool): [word: string, tone: "ok" | "warn" | "bad"] {
  if (!s.reporting) return [`No report for ${sayGap(Date.now() - Date.parse(s.updated_at))}`, "bad"];
  if (s.drain_failures >= TRIES_BAD) return ["Cannot save events", "bad"];
  const full = s.bytes >= s.max_bytes * FULL_BAD || waitedFor(s) >= s.max_age_seconds * 1000 * SHARE_BAD;
  return full ? ["Nearly full", "warn"] : ["Working", "ok"];
}

/** What happens to the events of a server in trouble. */
function Safe({ server: s }: { server: WebhookReplicaSpool }) {
  if (!s.reporting && s.events === 0) return <Note title="This server has stopped.">No events are waiting on its disk.</Note>;
  if (!s.reporting) return <Note tone="warn" title="This server has stopped.">The {plural(s.events, "event")} on its disk {s.events === 1 ? "is" : "are"} saved when it starts again. Other servers cannot read them.</Note>;
  if (s.drain_failures < TRIES_BAD) return null;
  const most = s.max_age_seconds * 1000;
  const left = most - waitedFor(s);
  return <Note tone="warn" title="The events are stored on its disk,">and the server tries again automatically. {left < most * (1 - LATE) ? `New events will be rejected in ${sayGap(Math.max(0, left))}.` : `New events are rejected when events have waited for ${sayGap(most)}.`}</Note>;
}

const short = (ms: number) => (ms < 60_000 ? plural(Math.max(1, Math.round(ms / 1000)), "second") : sayGap(ms));

function OneServer({ server: s }: { server: WebhookReplicaSpool }) {
  const [word, tone] = wordOf(s);
  return (
    <li className="grid content-start gap-2 rounded-md border p-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3"><b className="min-w-0 wrap-anywhere">{s.replica}</b><Status word={word} tone={tone} /></div>
      <Facts>
        <Fact label="Waiting">{plural(s.events, "event")}, {formatBytes(s.bytes)} of {formatBytes(s.max_bytes)}</Fact>
        <Fact label="Oldest event">{s.events && s.oldest_at ? short(waitedFor(s)) : "None"} <span className="text-muted-foreground">New events are rejected after {sayQuantity(s.max_age_seconds, DURATION)}.</span></Fact>
        <Fact label={`Saved since ${sayWhen(new Date(s.started_at))}`}>{plural(s.drained_events, "event")}</Fact>
        {s.drain_failures > 0 && <Fact label="Failed attempts">{sayCount(s.drain_failures)} in a row</Fact>}
        {s.last_error && <Fact label="Last error"><span className="wrap-anywhere">{s.last_error}</span></Fact>}
      </Facts>
      <Safe server={s} />
    </li>
  );
}

function Servers({ servers }: { servers: WebhookReplicaSpool[] }) {
  const [all, setAll] = useState(false);
  if (servers.length === 0) {
    return <Card className="grid gap-1 px-3.5 py-3"><h2 className="text-base font-semibold">No event buffer</h2><p>This portal saves each event in the file storage before it responds to the sender.</p></Card>;
  }
  return (
    <Card className="grid gap-2 px-3.5 py-3">
      <h2 className="text-base font-semibold">Waiting events</h2>
      <p className="text-muted-foreground">A server writes events to its own disk and responds to the sender. It then saves them in the file storage.</p>
      <ul className="grid gap-3 lg:grid-cols-2">{(all ? servers : servers.slice(0, FEW)).map((s) => <OneServer key={s.replica} server={s} />)}</ul>
      {servers.length > FEW && <div><Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${servers.length}`}</Button></div>}
    </Card>
  );
}

/** What the lines of a time have in common. */
function useAxis(data: WebhookStatusOverview, range: TimeRange) {
  const step = stepOf(range);
  const starts = startsOf(data, step);
  const { moments, step: name } = momentsFrom(starts.map((at) => new Date(at).toISOString()));
  return { step, starts, name, line: { kind: "lines" as const, moments, step: name, period: sayRange(range, today()) } };
}

function Flow({ data, range }: { data: WebhookStatusOverview; range: TimeRange }) {
  const { step, starts, name, line } = useAxis(data, range);
  const { replicas, waiting } = data.history;
  const sums = (of: "received_events" | "drained_events") => orNone(perStep(replicas, starts, step, (p) => p[of], add));
  // What waits on several servers at one moment adds up. Then the largest moment of a step counts.
  const byMoment = [...replicas.reduce((all, p) => all.set(p.at, (all.get(p.at) ?? 0) + p.spool_events), new Map<string, number>())].map(([at, events]) => ({ at, events }));
  const now = data.spools.reduce((n, s) => n + s.events, 0);
  const most = waiting && waiting.events > 0 ? `. Maximum: ${sayCount(waiting.events)}, ${sayWhen(new Date(waiting.at))}` : "";
  return (
    <div className={data.spools.length ? TWO : "grid gap-3"}>
      <Chart {...line} title="Received and saved" sub={`Per ${name}, on all servers. If fewer events are saved than received, events are waiting`} format={formatCount} series={[{ name: "Received", tone: 1, values: sums("received_events") }, { name: "Saved", tone: 2, values: sums("drained_events") }]} />
      {data.spools.length > 0 && <Chart {...line} title="Waiting events" sub={`Most events waiting at the same time${most}`} format={formatCount} series={[{ name: "Waiting", tone: 1, values: orNone(perStep(byMoment, starts, step, (p) => p.events, Math.max)), overall: now }]} />}
    </div>
  );
}

const inMinutes = (minutes: number) => `${minutes.toFixed(1)} min`;

function Packing({ data, range }: { data: WebhookStatusOverview; range: TimeRange }) {
  const { step, starts, line } = useAxis(data, range);
  if (range.key === "1h") {
    return <Card className="grid content-start gap-1 px-3.5 py-3"><h2 className="text-base font-semibold">Creating files</h2><p className="text-muted-foreground">The events of each hour are combined into one file. Choose 24 hours or more to see how long this takes.</p></Card>;
  }
  const lags = data.history.compactions.map((c) => ({ at: c.window_start, minutes: c.lag_seconds / 60 }));
  const usual = lags.map((l) => l.minutes).sort((a, b) => a - b)[Math.floor(lags.length / 2)] ?? null;
  return (
    <Chart
      {...line}
      title="File creation time"
      sub="Minutes after the end of the hour, for the slowest source. The number above the chart is the median"
      format={inMinutes}
      axis={(n) => String(n)}
      nothing={{ word: "no files", some: "Gaps mean that there were no events to put into a file.", all: "No files were created in this period." }}
      series={[{ name: "Created after", tone: 1, values: perStep(lags, starts, step, (l) => l.minutes, Math.max), overall: usual }]}
    />
  );
}

function Stored({ data, go }: { data: WebhookStatusOverview; go: (path: string) => void }) {
  const rows = data.history.storage.map((s) => ({ key: s.source, name: s.source, value: s.raw_bytes + s.compacted_bytes })).filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
  return <Breakdown title="Storage by source" sub="Current values" format={formatBytes} rows={rows} none="No stored events yet." onOpen={(row) => go(sourceAt(row.key!))} />;
}

/** The server packs the events of a whole hour in its memory. */
function LargestHour({ data: { history: { sizing } } }: { data: WebhookStatusOverview }) {
  const { largest, memory_limit_bytes: limit } = sizing;
  if (!largest) return null;
  return (
    <Capacity
      title={`Memory needed for the largest file (${largest.source})`}
      used={largest.decoded_bytes}
      limit={limit || null}
      over={`Create the files of ${largest.source} more often, or give the servers more memory.`}
      told={`A server needs enough memory for the largest file. A warning is shown at ${sizing.warn_at_percent}%.`}
      unlimited="The servers have no memory limit."
      outlook={sizing.warning && <><b>This is more than half of the memory.</b> Create the files of {largest.source} more often, or give the servers more memory.</>}
    />
  );
}

/** How the servers keep up with what comes in. They hold the events of every source. */
export function ServersTab({ place, show, go, action }: { place: Place; show: (place: Partial<Place>) => void; go: (path: string) => void; action: React.ReactNode }) {
  const { range, source } = place;
  const read = useWebhookNumbers(range);
  const { data: total } = useSourceTotal();
  if (total === 0) return <Say icon={Server} title="No events are waiting" actions={action}>No sources yet. Add a source to receive events.</Say>;
  return (
    <>
      {source && <p className="text-muted-foreground">The servers process the events of all sources, so this section is not limited to <b className="wrap-anywhere">{source}</b>.</p>}
      <Numbers read={read} what="The servers" shape={SHAPE} still="The sources are not affected.">
        {(data) => (
          <>
            <Servers servers={data.spools} />
            <Time value={range} compared=" " onChange={(next) => show({ range: next })} />
            <Flow data={data} range={range} />
            <div className={TWO}><Packing data={data} range={range} /><Stored data={data} go={go} /></div>
            <LargestHour data={data} />
          </>
        )}
      </Numbers>
    </>
  );
}
