import { useToolActivity, type ToolActivity, type ToolPage } from "@/api/admin/hooks/tools";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { Note } from "@/components/ui/say";
import { formatShare } from "@/lib/chart";
import { sayRange, type TimeRange } from "@/lib/chartTime";
import { plural } from "@/lib/values";
import { callsPath, countedIn, mid, readRange, today, withRange, writeRange, type Filters } from "@/pages/dashboard/address";
import { CallFigures, CallsChart } from "@/pages/dashboard/mcp/McpTab";
import { FILTER_OF, NO_CALLS, useShares } from "@/pages/dashboard/mcp/shares";
import { ByPersona, Latency, TopUsers } from "@/pages/dashboard/mcp/Usage";
import { Numbers, Section, TWO, type Shape } from "@/pages/dashboard/Numbers";
import { RecentCalls } from "./RecentCalls";

const RANGES = ["1h", "6h", "24h", "7d"] as const;
const USUAL: TimeRange = { key: "24h" };
const LONGEST = 90;

const SHAPE: Shape = {
  figures: ["Calls", "Failed", "Waited for a person", "Success rate", "Average time", "People"],
  rows: [{ titles: ["Calls", "Why calls failed"], height: 250 }, { titles: ["Recent calls"], height: 220 }],
};

interface PartProps {
  data: ToolActivity;
  at: string;
  period: string;
  callsOf: (filters?: Filters, at?: string) => string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

function Reasons({ data, period, callsOf, onNavigate }: PartProps) {
  const { calls, failed } = data.now;
  const rows = useShares("reason", data.by.reason, (s) => s.failed, (s) => formatShare(s.failed, failed));
  return <Breakdown title="Why calls failed" sub={failed > 0 ? `${plural(failed, "failed call")}, ${mid(period)}` : period} first={5} rows={rows} none={calls > 0 ? "No call failed in this time." : NO_CALLS} onOpen={(row) => onNavigate(callsOf({ st: "failed", [FILTER_OF.reason]: row.key }))} />;
}

function Sources({ data, period, callsOf, onNavigate }: PartProps) {
  const rows = useShares("source", data.by.source, (s) => s.calls);
  return <Breakdown title="Where the calls come from" sub={period} whole={data.now.calls} rows={rows} none={NO_CALLS} onOpen={(row) => onNavigate(callsOf({ [FILTER_OF.source]: row.key }))} />;
}

/** How often a tool is called, by whom, what fails and how long it takes (#3442). */
export function ActivityTab({ tool, currentPath, onNavigate }: { tool: ToolPage; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  if (!tool.counted) return <Note tone="warn" title="Events are not recorded on this server.">So it is not known how often this tool is used. It is turned on under “audit” in the server’s configuration file.</Note>;
  return <Activity name={tool.name} currentPath={currentPath} onNavigate={onNavigate} />;
}

function Activity({ name, currentPath, onNavigate }: { name: string; currentPath: string; onNavigate: PartProps["onNavigate"] }) {
  const range = readRange(new URLSearchParams(currentPath.replace(/^[^?]*/, "").replace(/#.*$/, "")).get("at"), USUAL);
  const at = writeRange(range);
  const read = useToolActivity(name, at);
  const period = sayRange(range, today());
  return (
    <>
      <TimeRangeControl ranges={RANGES} value={range} longest={LONGEST} keeps={read.data?.kept_days || undefined} onChange={(next) => onNavigate(withRange(currentPath, next), { replace: true })} />
      <Numbers read={read} what="The numbers of this tool" shape={SHAPE} still="The other tabs still work.">
        {(data) => {
          const callsOf = (filters?: Filters, when = countedIn(at, data)) => callsPath(when, { tool: name, ...filters });
          const part = { data, at, period, callsOf, onNavigate };
          return (
            <>
              <CallFigures {...part} />
              <div className={TWO}><CallsChart title="Calls" {...part} /><Reasons {...part} /></div>
              <RecentCalls tool={name} at={at} period={period} calls={data.now.calls} failed={data.now.failed} currentPath={currentPath} onNavigate={onNavigate} allPath={callsOf} />
              <Section title="Who uses it and how long it takes">
                <div className={TWO}><Latency title="How long it takes" data={data} period={period} /><TopUsers {...part} /></div>
                <div className={TWO}><ByPersona {...part} /><Sources {...part} /></div>
              </Section>
            </>
          );
        }}
      </Numbers>
    </>
  );
}
