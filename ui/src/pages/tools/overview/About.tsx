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
  if (!connection) return <>None. It is part of the platform</>;
  return <InnerLink to={`/admin/connections/${kind}/${encodeURIComponent(connection)}`} go={go}>{connection}</InnerLink>;
}

function lastDay({ counted, calls, failed, name }: ToolPage, go: Go): ReactNode {
  if (!counted) return "Not known. Events are not recorded on this server";
  if (calls === 0) return "No calls";
  return <>{plural(calls, "call")}, {failed ? `${sayCount(failed)} failed` : "none failed"}<br /><InnerLink to={toolPath(name, "activity")} go={go}>See the activity</InnerLink></>;
}

/** The facts about a tool, in one card. */
export function About({ tool, go }: { tool: ToolPage; go: Go }) {
  const { word, help } = EFFECTS[tool.effect];
  return (
    <SectionCard title="About this tool">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <SideFact label="What it can do">{word}<span className="block text-muted-foreground">{help}</span></SideFact>
        <SideFact label="Kind">{tool.kind_name}</SideFact>
        <SideFact label="Connection"><From tool={tool} go={go} /></SideFact>
        <SideFact label="Name for assistants"><CopyId id={tool.name} what="the name for assistants" whole /></SideFact>
        <SideFact label="Last 24 hours">{lastDay(tool, go)}</SideFact>
      </div>
    </SectionCard>
  );
}
