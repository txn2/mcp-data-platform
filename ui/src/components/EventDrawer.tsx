import type { AuditEvent } from "@/api/admin/types";
import { usePersonas, useToolSchemas } from "@/api/admin/hooks";
import { ExternalBadge } from "@/components/ExternalBadge";
import { useInspectorStore } from "@/stores/inspector";
import { StatusBadge } from "@/components/cards/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { DrawerShell } from "@/components/patterns/DrawerShell";
import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { formatDuration } from "@/lib/formatDuration";
import { isHeld } from "@/lib/heldCall";
import { CallOutcomeBadge } from "@/components/cards/CallOutcomeBadge";
import { PrincipalLabel } from "@/components/PrincipalLabel";
import { Play } from "lucide-react";

export function EventDrawer({
  event,
  onClose,
  onNavigate,
  replayable = true,
  sessionPath,
}: {
  event: AuditEvent;
  onClose: () => void;
  onNavigate?: (path: string) => void;
  // replayable offers the Inspector. It reads the tool catalogue, which is an
  // administrator's read, so a user surface passes false: the same drawer
  // without a call it would be refused (#1797).
  replayable?: boolean;
  // sessionPath is where the call's session id leads. Omitted, the id reads as
  // plain text -- which is what a reader opening this FROM that session wants,
  // since the link would lead back to the page they are on.
  sessionPath?: (sessionId: string) => string;
}) {
  const { data: schemasData } = useToolSchemas({ enabled: replayable });
  // The persona list is an administrator's read, as the tool catalogue is.
  const { data: personaList } = usePersonas(replayable && !!event.persona);
  const external = personaList?.personas.some((p) => p.name === event.persona && p.external) ?? false;
  const setReplayIntent = useInspectorStore((s) => s.setReplayIntent);

  const schemas = schemasData?.schemas ?? {};
  const toolExists = event.tool_name in schemas;

  const handleReplay = () => {
    setReplayIntent({
      tool_name: event.tool_name,
      connection: event.connection ?? "",
      parameters: event.parameters ?? {},
      event_id: event.id,
      event_timestamp: event.timestamp,
    });
    // Navigate to the search-param URL the Tools page actually reads
    // (ToolsPage.readSelectionFromURL keys on ?selected=<tool>&tab=<tab>).
    // This selects the event's tool and opens the Try It tab so the mounted
    // ToolDetail matches the stashed replay intent and pre-fills the form.
    // The legacy "#explore" hash set no search params, so the page fell back
    // to the first tool on the Overview tab and the intent was never consumed.
    onNavigate?.(
      `/admin/tools?selected=${encodeURIComponent(event.tool_name)}&tab=tryit`,
    );
  };

  const offered = onNavigate && replayable;
  const replay = !offered ? undefined : event.arguments_not_kept ? (
    <p className="text-xs text-muted-foreground">
      Replay is not offered: there are no arguments to fill in.
    </p>
  ) : (
    <div>
      <Button
        type="button"
        onClick={handleReplay}
        disabled={!toolExists}
        title={
          toolExists
            ? "Open this tool call in the Inspector with parameters pre-filled"
            : `Tool "${event.tool_name}" is not in the current catalog`
        }
      >
        <Play />
        Replay in Inspector
      </Button>
      {!toolExists && (
        <p className="mt-1.5 text-xs text-muted-foreground">
          Tool not found in current catalog
        </p>
      )}
    </div>
  );

  return (
    <DrawerShell title="Event Detail" onClose={onClose} footer={replay}>
      <div className="grid grid-cols-2 gap-3 text-sm">
        <div>
          <p className="text-xs text-muted-foreground">Event ID</p>
          <p className="font-mono text-xs">{event.id}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Timestamp</p>
          <p>{new Date(event.timestamp).toLocaleString()}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">User</p>
          <p>
            <PrincipalLabel userId={event.user_id} email={event.user_email} />
          </p>
          {event.signed_in_email && event.signed_in_email !== event.user_email && (
            <p className="text-xs text-muted-foreground">Signed in as {event.signed_in_email}</p>
          )}
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Persona</p>
          <p className="flex items-center gap-1.5">
            {heldPersonas(event)}
            {external && <ExternalBadge />}
          </p>
          {event.allowed_by && (event.personas?.length ?? 0) > 1 && (
            <p className="text-xs text-muted-foreground">Allowed by {event.allowed_by}</p>
          )}
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Tool</p>
          <p className="font-mono text-xs">{event.tool_name}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Toolkit</p>
          <p>
            {event.toolkit_kind} / {event.toolkit_name}
          </p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Connection</p>
          <p>{event.connection}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Duration</p>
          <p>{formatDuration(event.duration_ms)}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Status</p>
          <CallOutcomeBadge success={event.success} held={isHeld(event)} long />
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Enriched</p>
          <StatusBadge
            variant={event.enrichment_applied ? "success" : "neutral"}
          >
            {event.enrichment_applied ? "Yes" : "No"}
          </StatusBadge>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Transport</p>
          <p>{event.transport}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Session</p>
          {/* The session is the call's context, so it is a way there and not
              just an identifier to copy (#1318). Without a navigator the id
              still reads as plain text. */}
          {onNavigate && sessionPath && event.session_id ? (
            <button
              type="button"
              onClick={() => onNavigate(sessionPath(event.session_id))}
              className="break-all text-left font-mono text-xs text-primary hover:underline"
            >
              {event.session_id}
            </button>
          ) : (
            <p className="font-mono text-xs">{event.session_id}</p>
          )}
        </div>
      </div>

      <div className="grid grid-cols-3 gap-3 text-sm">
        <div>
          <p className="text-xs text-muted-foreground">Request Chars</p>
          <p>{event.request_chars.toLocaleString()}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Response Chars</p>
          <p>{event.response_chars.toLocaleString()}</p>
        </div>
        <div>
          <p className="text-xs text-muted-foreground">Content Blocks</p>
          <p>{event.content_blocks}</p>
        </div>
      </div>

      {event.error_message && (
        <div>
          <p className="text-xs text-muted-foreground">
            Error Message
            {event.error_category && (
              <span className="ml-2 font-mono">{event.error_category}</span>
            )}
          </p>
          <Alert variant="destructive" className="mt-1">
            <AlertDescription className="break-words">
              {event.error_message}
            </AlertDescription>
          </Alert>
        </div>
      )}

      {event.purpose && (
        <div>
          <p className="mb-1 text-xs text-muted-foreground">Purpose</p>
          <p className="whitespace-pre-wrap break-words rounded bg-muted p-3 text-sm">
            {event.purpose}
          </p>
        </div>
      )}

      {event.arguments_not_kept && <ArgumentsNotKept connection={event.connection} />}

      {event.parameters && Object.keys(event.parameters).length > 0 && (
        <div>
          <p className="mb-1 text-xs text-muted-foreground">Parameters</p>
          <pre className="overflow-auto whitespace-pre-wrap break-words rounded bg-muted p-3 text-xs">
            {JSON.stringify(event.parameters, null, 2)}
          </pre>
        </div>
      )}
    </DrawerShell>
  );
}

/** heldPersonas are every persona the caller held, else the one recorded. */
function heldPersonas(event: AuditEvent): string {
  if (event.personas && event.personas.length > 0) return event.personas.join(", ");
  return event.persona || "-";
}
