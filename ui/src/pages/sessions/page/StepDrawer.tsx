import { Play, SquareArrowOutUpRight } from "lucide-react";

import { usePersonas, useToolSchemas } from "@/api/admin/hooks";
import type { AuditEvent } from "@/api/admin/types";
import { useStep, type SessionStep } from "@/api/portal/hooks/sessions";
import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { ExternalBadge } from "@/components/ExternalBadge";
import { PrincipalLabel } from "@/components/PrincipalLabel";
import { Button } from "@/components/ui/button";
import { RecordDrawer, type RecordShown } from "@/components/ui/detail-record";
import { openHere } from "@/components/ui/list-name";
import type { Neighbors } from "@/components/ui/list-sheet";
import { CopyId, Fact, Gap } from "@/components/ui/values";
import { endingOf, type Ending } from "@/lib/callRecord";
import { formatBytes } from "@/lib/format";
import { formatToolName } from "@/lib/formatToolName";
import { inBase } from "@/lib/inApp";
import { toolIcon } from "@/lib/toolKinds";
import { runAgainPath } from "@/lib/toolPath";
import { sayDuration, sayMomentInFull } from "@/lib/values";
import { callPath } from "../../calls/words";

const WORDS: Record<Ending, string> = { done: "Done", failed: "Failed", refused: "Refused", waiting: "Waiting for approval", planned: "Planned, not run" };

const HOLDS: Partial<Record<Ending, React.ReactNode>> = {
  waiting: <><b>It has not run yet.</b> Someone has to approve it first, and nothing has been changed.</>,
  planned: <><b>It was only planned.</b> The run recorded this step without making it, and nothing has been changed.</>,
};

type Go = (path: string) => void;

function whyOf({ error_message: text }: AuditEvent, ending: Ending): RecordShown["reason"] {
  if (!text || HOLDS[ending]) return undefined;
  const refused = ending === "refused";
  return { title: refused ? "Why it was not allowed" : "Why it failed", text, refused };
}

/** What only an administrator may look up: what the tool is called, whether it is still there, and who is a guest. */
function useKnown(all: boolean, event?: AuditEvent) {
  const { data: tools } = useToolSchemas({ enabled: all });
  const { data: personas } = usePersonas(all && Boolean(event?.persona));
  const schema = event && tools?.schemas[event.tool_name];
  return {
    title: schema?.title,
    gone: Boolean(event && tools && !schema),
    external: personas?.personas.some((p) => p.name === event?.persona && p.external) ?? false,
  };
}

type Known = ReturnType<typeof useKnown>;

function About({ event, known, tool }: { event: AuditEvent; known: Known; tool: string }) {
  const { signed_in_email: signedIn } = event;
  return (
    <>
      <Fact label="Who">
        <PrincipalLabel userId={event.user_id} email={event.user_email} />
        {signedIn && signedIn !== event.user_email && <div className="text-xs text-muted-foreground">Signed in as {signedIn}</div>}
        {known.external && <ExternalBadge />}
      </Fact>
      {event.purpose && <Fact label="Purpose"><span className="whitespace-pre-wrap">{event.purpose}</span></Fact>}
      <Fact label="Tool">
        {tool} <span className="font-mono text-code text-muted-foreground">{event.tool_name}</span>
        {known.gone && <div className="text-xs text-muted-foreground">No longer on the platform</div>}
      </Fact>
      {event.connection && <Fact label="Connection">{event.connection}</Fact>}
      {event.success && <Fact label="Sent back">{formatBytes(event.response_chars)}</Fact>}
    </>
  );
}

function Technical({ event }: { event: AuditEvent }) {
  const held = event.personas ?? [];
  const personas = held.length > 0 ? held.join(", ") : event.persona;
  return (
    <>
      <Fact label="Record"><CopyId id={event.id} what="the record’s identifier" /></Fact>
      <Fact label="Persona">
        {personas ? <div>{personas}</div> : <Gap kind="none" />}
        {event.allowed_by && held.length > 1 && <div className="text-xs text-muted-foreground">Allowed by {event.allowed_by}</div>}
      </Fact>
      {event.error_category && <Fact label="Kind of failure"><span className="font-mono text-code">{event.error_category}</span></Fact>}
      <Fact label="Size sent">{formatBytes(event.request_chars)}</Fact>
      <Fact label="Descriptions">{event.enrichment_applied ? "Added from the catalog" : "None added"}</Fact>
      <Fact label="Came in over">{event.transport}</Fact>
    </>
  );
}

function RunAgain({ event, gone, onNavigate }: { event: AuditEvent; gone: boolean; onNavigate: Go }) {
  const why = (event.arguments_not_kept && "the request was not recorded.") || (gone && "this tool is no longer on the platform.");
  if (why) return <span className="text-xs text-muted-foreground">It cannot be run again: {why}</span>;
  return <Way icon={Play} to={runAgainPath(event.tool_name, event.id)} onNavigate={onNavigate}>Run again in “Try it”</Way>;
}

function Way({ icon: Icon, to, onNavigate, children }: { icon: typeof Play; to: string; onNavigate: Go; children: React.ReactNode }) {
  return <Button asChild variant="outline"><a href={inBase(to)} onClick={openHere(() => onNavigate(to))}><Icon aria-hidden />{children}</a></Button>;
}

/** What the list knows of a step already, while the rest is on its way. */
function first(id: string, step?: SessionStep): RecordShown {
  const tool = step?.tool_title ?? "Step";
  return { id, icon: toolIcon(undefined), title: step?.connection ? `${tool}, ${step.connection}` : tool, word: "", when: "", about: null, technical: null };
}

function whole(event: AuditEvent, known: Known, actions: React.ReactNode): RecordShown {
  const tool = formatToolName(event.tool_name, known.title);
  const ending = endingOf(event);
  const moment = sayMomentInFull(new Date(event.timestamp));
  return {
    id: event.id,
    icon: toolIcon(event.toolkit_kind),
    title: event.connection ? `${tool}, ${event.connection}` : tool,
    word: WORDS[ending],
    tone: ending === "planned" ? "wait" : undefined,
    when: HOLDS[ending] ? moment : `${moment} · took ${sayDuration(event.duration_ms)}`,
    hold: HOLDS[ending],
    reason: whyOf(event, ending),
    actions,
    sent: event.parameters,
    notKept: event.arguments_not_kept && <ArgumentsNotKept connection={event.connection} />,
    connection: event.connection,
    about: <About event={event} known={known} tool={tool} />,
    technical: <Technical event={event} />,
  };
}

/** Its row has the name of the tool for everyone. */
const titled = (known: Known, step?: SessionStep): Known => (step ? { ...known, title: step.tool_title } : known);

interface StepDrawerProps {
  all: boolean;
  id: string;
  /** Its row, where the page of the list has it. */
  step?: SessionStep;
  steps?: Neighbors;
  onClose: () => void;
  onNavigate: Go;
}

/** One step beside its session: how it went and why, what was sent, and the way to its call. */
export function StepDrawer({ all, id, step, steps, onClose, onNavigate }: StepDrawerProps) {
  const { data: event, isError, refetch } = useStep(all, id);
  const known = useKnown(all, event);
  if (!event) return <RecordDrawer record={first(id, step)} load={isError ? "failed" : "loading"} onRetry={() => void refetch()} steps={steps} onClose={onClose} />;
  const actions = (step?.call_id || all) && (
    <>
      {step?.call_id && <Way icon={SquareArrowOutUpRight} to={callPath(all, step.call_id)} onNavigate={onNavigate}>Open this call</Way>}
      {all && <RunAgain event={event} gone={known.gone} onNavigate={onNavigate} />}
    </>
  );
  return <RecordDrawer record={whole(event, titled(known, step), actions || undefined)} steps={steps} onClose={onClose} />;
}
