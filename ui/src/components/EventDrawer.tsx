import { Database, Folder, LayoutGrid, Play, Plug, Search, Wrench, type LucideIcon } from "lucide-react";

import { usePersonas, useToolSchemas } from "@/api/admin/hooks";
import type { AuditEvent } from "@/api/admin/types";
import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { ExternalBadge } from "@/components/ExternalBadge";
import { PrincipalLabel } from "@/components/PrincipalLabel";
import { Button } from "@/components/ui/button";
import { RecordDrawer, type Neighbors, type RecordShown } from "@/components/ui/detail-record";
import { CopyId, Fact, Gap, ItemLink } from "@/components/ui/values";
import { endingOf, type Ending } from "@/lib/callRecord";
import { formatToolName } from "@/lib/formatToolName";
import { plural, sayDuration, sayMomentInFull } from "@/lib/values";
import { useInspectorStore } from "@/stores/inspector";

const ICONS: Record<string, LucideIcon> = { trino: Database, s3: Folder, api: Plug, graphql: Plug, mcp: Plug, search: Search, portal: LayoutGrid };

const WORDS: Record<Ending, string> = { done: "Done", failed: "Failed", refused: "Refused", waiting: "Waiting for approval", planned: "Planned, not run" };

const HOLDS: Partial<Record<Ending, React.ReactNode>> = {
  waiting: <><b>It has not run yet.</b> Someone has to approve it first, and nothing has been changed.</>,
  planned: <><b>It was only planned.</b> The run recorded this call without making it, and nothing has been changed.</>,
};

/** Every persona the caller held, else the one recorded. */
const heldPersonas = ({ personas, persona }: AuditEvent) => (personas?.length ? personas.join(", ") : persona);

function whyOf(event: AuditEvent, ending: Ending): RecordShown["reason"] {
  if (!event.error_message || ending === "waiting" || ending === "planned") return undefined;
  const refused = ending === "refused";
  return { title: refused ? "Why it was not allowed" : "Why it failed", text: event.error_message, refused };
}

function SessionFact({ event, sessionPath, onNavigate }: Pick<EventDrawerProps, "event" | "sessionPath" | "onNavigate">) {
  const id = event.session_id;
  if (!id) return <Gap kind="none">Not part of a session</Gap>;
  if (!onNavigate || !sessionPath) return <span className="font-mono text-code">{id}</span>;
  const path = sessionPath(id);
  return <ItemLink name={id} href={`/portal${path}`} onOpen={() => onNavigate(path)} />;
}

function AboutEvent({ event, external, tool, gone, ...links }: Pick<EventDrawerProps, "event" | "sessionPath" | "onNavigate"> & { external: boolean; tool: string; gone: boolean }) {
  return (
    <>
      <Fact label="Who">
        <PrincipalLabel userId={event.user_id} email={event.user_email} />
        {event.signed_in_email && event.signed_in_email !== event.user_email && <div className="text-xs text-muted-foreground">Signed in as {event.signed_in_email}</div>}
        {external && <ExternalBadge />}
      </Fact>
      {event.purpose && <Fact label="Purpose"><span className="whitespace-pre-wrap">{event.purpose}</span></Fact>}
      <Fact label="Tool">
        {tool} <span className="font-mono text-code text-muted-foreground">{event.tool_name}</span>
        {gone && <div className="text-xs text-muted-foreground">No longer on the platform</div>}
      </Fact>
      {event.connection && <Fact label="Connection">{event.connection}</Fact>}
      <Fact label="Session"><SessionFact event={event} {...links} /></Fact>
      {event.success && <Fact label="Sent back">{plural(event.response_chars, "character")}</Fact>}
    </>
  );
}

function Technical({ event }: { event: AuditEvent }) {
  const personas = heldPersonas(event);
  return (
    <>
      <Fact label="Record"><CopyId id={event.id} what="the record’s identifier" /></Fact>
      <Fact label="Persona">
        {personas ? <div>{personas}</div> : <Gap kind="none" />}
        {event.allowed_by && (event.personas?.length ?? 0) > 1 && <div className="text-xs text-muted-foreground">Allowed by {event.allowed_by}</div>}
      </Fact>
      {event.error_category && <Fact label="Kind of failure"><span className="font-mono text-code">{event.error_category}</span></Fact>}
      <Fact label="Size sent">{plural(event.request_chars, "character")}</Fact>
      <Fact label="Descriptions">{event.enrichment_applied ? "Added from the catalog" : "None added"}</Fact>
      <Fact label="Came in over">{event.transport}</Fact>
    </>
  );
}

const cannotRun = (event: AuditEvent, exists: boolean) => {
  if (event.arguments_not_kept) return "It cannot be run again, because the request was not recorded.";
  return exists ? "" : "It cannot be run again: this tool is no longer on the platform.";
};

function RunAgain({ failed, why, onRun }: { failed: boolean; why: string; onRun: () => void }) {
  if (why) return <span className="text-xs text-muted-foreground">{why}</span>;
  return <Button type="button" variant={failed ? "default" : "outline"} onClick={onRun}><Play />Run again in “Try It”</Button>;
}

interface EventDrawerProps {
  event: AuditEvent;
  onClose: () => void;
  onNavigate?: (path: string) => void;
  /** Offers to run it again. That reads the tool catalog, which only an administrator may, so a person's own list passes false (#1797). */
  replayable?: boolean;
  /** Where the call's session is. Left out where the reader came from that session. */
  sessionPath?: (sessionId: string) => string;
  /** The way to the call before and after it in the list. */
  steps?: Neighbors;
}

/** One recorded call: how it went and why, what was sent, and who made it. */
export function EventDrawer({ event, onClose, onNavigate, replayable = true, sessionPath, steps }: EventDrawerProps) {
  const { data: tools } = useToolSchemas({ enabled: replayable });
  const { data: known } = usePersonas(replayable && !!event.persona);
  const setReplayIntent = useInspectorStore((s) => s.setReplayIntent);
  const external = known?.personas.some((p) => p.name === event.persona && p.external) ?? false;
  const schema = tools?.schemas[event.tool_name];
  const tool = formatToolName(event.tool_name, schema?.title);
  const ending = endingOf(event);

  const runAgain = () => {
    setReplayIntent({
      tool_name: event.tool_name,
      connection: event.connection ?? "",
      parameters: event.parameters ?? {},
      event_id: event.id,
      event_timestamp: event.timestamp,
    });
    onNavigate?.(`/admin/tools?selected=${encodeURIComponent(event.tool_name)}&tab=tryit`);
  };

  const record: RecordShown = {
    id: event.id,
    icon: ICONS[event.toolkit_kind ?? ""] ?? Wrench,
    title: event.connection ? `${tool}, ${event.connection}` : tool,
    word: WORDS[ending],
    tone: ending === "planned" ? "wait" : undefined,
    when: HOLDS[ending] ? sayMomentInFull(new Date(event.timestamp)) : `${sayMomentInFull(new Date(event.timestamp))} · took ${sayDuration(event.duration_ms)}`,
    hold: HOLDS[ending],
    reason: whyOf(event, ending),
    actions: onNavigate && replayable && <RunAgain failed={ending === "failed"} why={tools ? cannotRun(event, Boolean(schema)) : ""} onRun={runAgain} />,
    sent: event.parameters,
    notKept: event.arguments_not_kept && <ArgumentsNotKept connection={event.connection} />,
    connection: event.connection,
    about: <AboutEvent event={event} external={external} tool={tool} gone={Boolean(replayable && tools && !schema)} sessionPath={sessionPath} onNavigate={onNavigate} />,
    technical: <Technical event={event} />,
  };
  return <RecordDrawer record={record} steps={steps} onClose={onClose} />;
}
