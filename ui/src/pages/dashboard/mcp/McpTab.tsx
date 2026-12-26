import * as React from "react";
import { BarChart3 } from "lucide-react";

import { useCallActivity, type CallActivity, type CallsBy } from "@/api/admin/hooks/dashboard";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Chart } from "@/components/ui/chart-plot";
import { ShowAs } from "@/components/ui/document-parts";
import { Figure, Figures } from "@/components/ui/figure";
import { Note, Say } from "@/components/ui/say";
import { formatShare, formatTook } from "@/lib/chart";
import { forEach, momentsFrom, sayRange } from "@/lib/chartTime";
import { plural } from "@/lib/values";
import { callsPath, countedIn, mid, stepOf, today, type Filters } from "../address";
import type { TabProps } from "../DashboardPage";
import { Counted, Numbers, TWO, type Shape } from "../Numbers";
import { Knowledge } from "./Knowledge";
import { RecentErrors } from "./RecentErrors";
import { FILTER_OF, NO_CALLS, useShares } from "./shares";
import { ToolsAndTime, WhoUsesIt } from "./Usage";

const SHAPE: Shape = {
  figures: ["Calls", "Failed", "Waited for a person", "Success rate", "Average time", "People", "Tools used", "Answers with background"],
  rows: [{ titles: ["Activity", "Failures"], height: 250 }, { titles: ["Recent Errors"], height: 220 }],
};

export interface CallsPart {
  data: CallActivity;
  /** The time as the lists take it. */
  at: string;
  /** "Last 7 days" */
  period: string;
  /** Where a number leads: the calls it counts. */
  callsOf: (filters?: Filters, at?: string) => string;
  onNavigate: (path: string) => void;
}

const share = (n: number) => formatShare(n, 1);

/** The figures about calls, of all tools or of one. */
export function CallFigures({ data: { now, before }, callsOf, onNavigate, children }: Omit<CallsPart, "data"> & { data: Pick<CallActivity, "now" | "before">; children?: React.ReactNode }) {
  const go = (filters?: Filters) => () => onNavigate(callsOf(filters));
  // Nothing earlier is known: the figures say so, where they compare.
  const was = (n: number | undefined) => n ?? null;
  return (
    <Figures>
      <Counted label="Calls" value={now.calls} before={was(before?.calls)} onOpen={go()} />
      <Counted label="Failed" value={now.failed} before={was(before?.failed)} good="down" of={now.calls > 0 && `${formatShare(now.failed, now.calls)} of all`} onOpen={go({ st: "failed" })} />
      <Counted label="Waited for a person" value={now.held} before={was(before?.held)} of="For an approval or an answer" onOpen={go({ st: "waited" })} />
      <Figure label="Success rate" value={was(now.success_rate)} before={was(before?.success_rate)} good="up" words={["higher", "lower"]} format={share} none="Nothing yet" why="No call has finished." of="Without calls that waited" />
      <Figure label="Average time" value={was(now.average_ms)} before={was(before?.average_ms)} good="down" words={["slower", "faster"]} format={formatTook} none="Nothing to time" why="Nothing ran." onOpen={go({ sort: "-ms" })} />
      <Counted label="People" value={now.people} before={was(before?.people)} onOpen={go({ sort: "by" })} />
      {children}
    </Figures>
  );
}

/** Both are about all tools. */
function ToolsUsed({ data: { now, before, tools }, onNavigate }: CallsPart) {
  const was = (n: number | undefined) => n ?? null;
  return (
    <>
      <Counted label="Tools used" value={now.tools} of={`Of ${plural(tools, "tool")}`} onOpen={() => onNavigate("/admin/tools")} />
      <Figure label="Answers with background" value={was(now.enriched)} before={was(before?.enriched)} good="up" words={["higher", "lower"]} format={share} none="Nothing yet" why="Nothing ran." of="Descriptions and rules added from the catalog" />
    </>
  );
}

/** The calls over time, by how they ended. */
export function CallsChart({ title, data: { steps, step }, period, callsOf, onNavigate }: Omit<CallsPart, "data"> & { title: string; data: Pick<CallActivity, "steps" | "step"> }) {
  const { moments, step: name } = momentsFrom(steps.map((s) => s.at));
  const all = steps.map((s) => s.worked + s.held + s.failed);
  return (
    <Chart
      title={title}
      sub={forEach(name)}
      kind="bars"
      moments={moments}
      step={name}
      period={period}
      nothing={{ word: "no calls", all: NO_CALLS }}
      series={[
        { name: "Worked", tone: 1, values: steps.map((s) => s.worked) },
        { name: "Waited", tone: "other", values: steps.map((s) => s.held) },
        { name: "Failed", tone: "error", values: steps.map((s) => s.failed) },
      ]}
      open={{ label: (i) => `Show the ${plural(all[i]!, "call")}`, run: (i) => onNavigate(callsOf(undefined, stepOf(steps, i, step))) }}
    />
  );
}

const BY: { value: CallsBy; label: string }[] = [
  { value: "reason", label: "Reason" },
  { value: "tool", label: "Tool" },
  { value: "source", label: "Source" },
  { value: "persona", label: "Persona" },
];

function Failures({ data, period, callsOf, onNavigate }: CallsPart) {
  const [by, setBy] = React.useState<CallsBy>("reason");
  const note = ({ calls, failed }: { calls: number; failed: number }) => (by === "tool" ? `${formatShare(failed, calls)} of its calls` : formatShare(failed, data.now.failed));
  const rows = useShares(by, data.by[by], (s) => s.failed, note);
  return (
    <Breakdown
      title="Failures"
      sub={data.now.failed > 0 ? `${plural(data.now.failed, "failed call")}, ${mid(period)}` : period}
      by={<ShowAs label="Count the failures by" value={by} onChange={setBy} options={BY} className="max-w-full" />}
      first={5}
      rows={rows}
      none={data.now.calls > 0 ? "No call failed in this time." : NO_CALLS}
      onOpen={(row) => onNavigate(callsOf({ st: "failed", [FILTER_OF[by]]: row.key }))}
    />
  );
}

const NobodyYet = () => (
  <Say icon={BarChart3} title="Nobody has used the platform yet">When someone connects an assistant or runs a tool, the calls are counted here.</Say>
);

const NotRecorded = () => (
  <Note tone="warn" title="Calls are not recorded.">So there are no numbers about them, and no list of events. It is turned on under “audit” in the server’s configuration file.</Note>
);

/** Nothing in this time and nothing before it: nobody has used it. */
const isUnused = ({ now, before, other }: CallActivity) => now.calls === 0 && before?.calls === 0 && other.length === 0;

/** How much the platform is used, what fails and why (#3435). */
export function McpTab({ place: { range, at }, currentPath, onNavigate }: TabProps) {
  const read = useCallActivity(at);
  const period = sayRange(range, today());
  return (
    <Numbers read={read} what="The numbers of the calls" shape={SHAPE} still="The other tabs still work, and every call is on the Events tab.">
      {(data) => {
        if (!data.recording) return <NotRecorded />;
        if (isUnused(data)) return <NobodyYet />;
        const part: CallsPart = { data, at, period, callsOf: (filters, when = countedIn(at, data)) => callsPath(when, filters), onNavigate };
        return (
          <>
            <CallFigures {...part}><ToolsUsed {...part} /></CallFigures>
            <div className={TWO}><CallsChart title="Activity" {...part} /><Failures {...part} /></div>
            <RecentErrors at={at} period={period} currentPath={currentPath} onNavigate={onNavigate} />
            <WhoUsesIt {...part} />
            <ToolsAndTime {...part} />
            <Knowledge onNavigate={onNavigate} />
          </>
        );
      }}
    </Numbers>
  );
}
