import { useRhythm, type CallActivity } from "@/api/admin/hooks/dashboard";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { WeekChart } from "@/components/ui/chart-week";
import { formatCount, formatShare, formatTook } from "@/lib/chart";
import { momentsFrom } from "@/lib/chartTime";
import { plural } from "@/lib/values";
import { countedIn, eventsPath, mid } from "../address";
import { EVENT_KINDS } from "../events/words";
import { Section, THREE, TWO } from "../Numbers";
import { byWeek } from "../week";
import type { CallsPart } from "./McpTab";
import { FILTER_OF, NO_CALLS, useShares } from "./shares";

type Counts = Pick<CallsPart, "period" | "callsOf" | "onNavigate"> & { data: Pick<CallActivity, "now" | "by"> };

export function TopUsers({ data, period, callsOf, onNavigate }: Counts) {
  const rows = useShares("person", data.by.person, (s) => s.calls);
  return <Breakdown title="Top Users" sub={`People, keys and scripts, ${mid(period)}`} first={5} whole={data.now.calls} rows={rows} none={NO_CALLS} onOpen={(row) => onNavigate(callsOf({ [FILTER_OF.person]: row.key }))} />;
}

export function ByPersona({ data, period, callsOf, onNavigate }: Counts) {
  const rows = useShares("persona", data.by.persona, (s) => s.calls);
  return <Breakdown title="By Persona" sub={period} whole={data.now.calls} rows={rows} none={NO_CALLS} onOpen={(row) => onNavigate(callsOf({ [FILTER_OF.persona]: row.key }))} />;
}

function ByKind({ data, period, callsOf, onNavigate }: CallsPart) {
  const rows = useShares("kind", data.by.kind, (s) => s.calls);
  return <Breakdown title="By Kind of Tool" sub={period} whole={data.now.calls} rows={rows} none={NO_CALLS} onOpen={(row) => onNavigate(callsOf({ [FILTER_OF.kind]: row.key }))} />;
}

export const WhoUsesIt = (part: CallsPart) => (
  <Section title="Who uses it"><div className={THREE}><TopUsers {...part} /><ByPersona {...part} /><ByKind {...part} /></div></Section>
);

const failedNote = (failed: number) => (failed > 0 ? `${formatCount(failed)} failed` : "none failed");

function TopTools({ data, period, callsOf, onNavigate }: CallsPart) {
  const rows = useShares("tool", data.by.tool, (s) => s.calls, (s) => `${formatShare(s.calls, data.now.calls)}, ${failedNote(s.failed)}`);
  return <Breakdown title="Top Tools" sub={period} first={8} rows={rows} none={NO_CALLS} onOpen={(row) => onNavigate(callsOf({ tool: row.key }))} />;
}

/** How long the calls took over time. */
export function Latency({ title = "Latency", data: { steps, now }, period }: { title?: string; data: Pick<CallActivity, "steps" | "now">; period: string }) {
  const { moments, step } = momentsFrom(steps.map((s) => s.at));
  return (
    <Chart
      title={title}
      sub={`How long calls took, for each ${step}`}
      kind="lines"
      moments={moments}
      step={step}
      period={period}
      format={formatTook}
      nothing={{ word: "nothing to time", all: NO_CALLS }}
      series={[
        { name: "Half took less than", tone: 1, values: steps.map((s) => s.median_ms ?? null), overall: now.median_ms ?? null },
        { name: "19 of 20 took less than", tone: 2, values: steps.map((s) => s.p95_ms ?? null), overall: now.p95_ms ?? null },
      ]}
    />
  );
}

function Rhythm() {
  const { data, isPending, isError, refetch } = useRhythm("calls");
  return <WeekChart title="Usage Rhythm" sub="Calls by day and hour. Always the last 7 days." period="Last 7 days" loading={isPending} failed={isError} onRetry={() => void refetch()} format={(n) => plural(n, "call")} values={byWeek(data?.hours)} />;
}

function OtherEvents({ data, data: { other }, at, period, onNavigate }: CallsPart) {
  const rows = other.map((o) => ({ key: o.value, name: EVENT_KINDS[o.value] ?? o.name ?? o.value, value: o.calls })).filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
  return <Breakdown title="Other events" sub={`Recorded, but not calls of a tool. ${period}`} first={9} rows={rows} none="No other events in this time." onOpen={(row) => onNavigate(eventsPath(countedIn(at, data), { event: row.key }))} />;
}

export const ToolsAndTime = (part: CallsPart) => (
  <Section title="Tools and time">
    <div className={TWO}><TopTools {...part} /><Latency {...part} /></div>
    <div className={TWO}><Rhythm /><OtherEvents {...part} /></div>
  </Section>
);
