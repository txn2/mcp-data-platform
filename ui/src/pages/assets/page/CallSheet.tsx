import { Person } from "@/components/patterns/Person";
import { FactRow, FactRows } from "@/components/reading/FactCard";
import { Button } from "@/components/ui/button";
import { CodeBlock, CopyLine } from "@/components/ui/code";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { formatToolName } from "@/lib/formatToolName";
import { displayRef } from "@/lib/refScheme";
import { sayDuration } from "@/lib/values";
import { callTitle, sentText, type OneCall } from "./calls";

interface Props {
  one: OneCall;
  version?: number;
  owner: string;
  onClose: () => void;
  /** For whoever may read the session it was asked in. */
  onSession?: () => void;
}

const WHAT = { sql: "Query", api: "Request", tool: "Request" };

/** One query or request that an asset was built from: what was sent, by whom, and how it ended. */
export function CallSheet({ one, version, owner, onClose, onSession }: Props) {
  const { call, named } = one;
  const { outcome, error, connection, duration_ms: took, timestamp, tool, kind, event_id: event } = call;
  const failed = outcome === "error";
  return (
    <Sheet open onClose={onClose} wide startAt="title" title={callTitle(call)} footer={<>{onSession && <Button type="button" variant="outline" onClick={onSession}>Open session</Button>}<Button type="button" variant="outline" onClick={onClose}>Close</Button></>}>
      <FactRows>
        <FactRow label="Result">{failed ? `Failed${error ? `: ${error}` : ""}` : "Completed"}{Boolean(took) && `, in ${sayDuration(took!)}`}</FactRow>
        {connection && <FactRow label="Connection">{connection}</FactRow>}
        <FactRow label="Requested"><When at={timestamp} /></FactRow>
        <FactRow label="Requested by"><Person email={owner} /> with an assistant</FactRow>
        <FactRow label="Program">{formatToolName(tool)}</FactRow>
        {version !== undefined && <FactRow label="Used in">Version {version}{named && "(named as a source by the assistant)"}</FactRow>}
      </FactRows>
      <CodeBlock title={WHAT[kind]} text={sentText(call)} language={kind === "sql" ? "SQL" : undefined} />
      {event && <CopyLine title="Reference for assistants" text={displayRef(`mcp:call:${event}`)} />}
    </Sheet>
  );
}
