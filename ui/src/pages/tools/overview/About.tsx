import type { ReactNode } from "react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SideFact } from "@/components/ui/detail-fact";
import { CopyId } from "@/components/ui/values";
import { toolPath } from "@/lib/toolPath";
import { plural, sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { EFFECTS } from "../words";

type Go = (path: string) => void;

function From({ tool: { connection, connection_chosen, kind }, go }: { tool: ToolPage; go: Go }) {
  if (connection_chosen) return <>Chosen with each call</>;
  if (!connection) return <>None (platform tool)</>;
  return <InnerLink to={`/admin/connections/${kind}/${encodeURIComponent(connection)}`} go={go}>{connection}</InnerLink>;
}

function lastDay({ counted, calls, failed, name }: ToolPage, go: Go): ReactNode {
  if (!counted) return "Unknown. Events are not recorded on this server";
  if (calls === 0) return "No calls";
  return <>{plural(calls, "call")}, {failed ? `${sayCount(failed)} failed` : "none failed"}<br /><InnerLink to={toolPath(name, "activity")} go={go}>View activity</InnerLink></>;
}

/** The facts about a tool, in one card. */
export function About({ tool, go }: { tool: ToolPage; go: Go }) {
  const { word, help } = EFFECTS[tool.effect];
  return (
    <SectionCard title="About this tool">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <SideFact label="Effect">{word}<span className="block text-muted-foreground">{help}</span></SideFact>
        <SideFact label="Type">{tool.kind_name}</SideFact>
        <SideFact label="Connection"><From tool={tool} go={go} /></SideFact>
        <SideFact label="Tool name"><CopyId id={tool.name} what="the tool name" whole /></SideFact>
        <SideFact label="Last 24 hours">{lastDay(tool, go)}</SideFact>
      </div>
    </SectionCard>
  );
}
