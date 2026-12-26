import { Play } from "lucide-react";

import type { EventPage, EventResult, useEvent } from "@/api/admin/hooks/events";
import { useName } from "@/api/portal/hooks/names";
import { ArgumentsNotKept } from "@/components/ArgumentsNotKept";
import { PrincipalLabel } from "@/components/PrincipalLabel";
import { Button } from "@/components/ui/button";
import { RecordDrawer, type RecordShown } from "@/components/ui/detail-record";
import { openHere } from "@/components/ui/list-name";
import { ListSheet } from "@/components/ui/list-sheet";
import { CopyId, Fact, Gap, Who } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import type { Tone } from "@/lib/status";
import { toolIcon } from "@/lib/toolKinds";
import { runAgainPath } from "@/lib/toolPath";
import { plural, sayDuration, sayMomentInFull, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { CALLS } from "../address";

export const RESULTS: Record<EventResult, { word: string; tone: Tone; help: string }> = {
  worked: { word: "Successful", tone: "ok", help: "The call returned a result" },
  failed: { word: "Failed", tone: "bad", help: "The call returned an error or was rejected by the platform" },
  waited: { word: "Waiting", tone: "wait", help: "The call requires approval, or was only recorded by a planned run. It was not run" },
};

type Go = (path: string) => void;

const REFUSED = ["authorization_denied", "search_required"];

function Hold({ item, onNavigate }: { item: EventPage; onNavigate: Go }) {
  if (item.event.error_category === "planned") return <><b>A planned run recorded this call.</b> It was not sent.</>;
  const path = `/approvals/${encodeURIComponent(item.approval_id ?? "")}`;
  return (
    <>
      <b>The call was not run,</b> because it was waiting for a person.{" "}
      {item.approval_id && <InnerLink inText to={path} go={onNavigate}>View request</InnerLink>}
    </>
  );
}

function whyOf({ result, reason_name, event }: EventPage): RecordShown["reason"] {
  if (result !== "failed") return undefined;
  const refused = REFUSED.includes(event.error_category ?? "");
  return { title: refused ? "Reason for rejection" : "Error", text: event.error_message || reason_name || "No error message was recorded.", refused };
}

/** Whoever made the call: a person by name, a key or a script by its own. */
export function Caller({ person }: { person: string }) {
  const name = useName(person);
  if (!person) return <Gap kind="unknown" />;
  return person.includes("@") ? <Who name={name} email={person} showEmail /> : <PrincipalLabel userId={person} />;
}

function Session({ item: { session, session_facts: facts }, onNavigate, onOnly }: { item: EventPage; onNavigate: Go; onOnly?: (session: string) => void }) {
  if (!session) return <Gap kind="none">Not part of a session</Gap>;
  const path = `/admin/sessions/${encodeURIComponent(session)}`;
  return (
    <div className="grid justify-items-start gap-1.5">
      <InnerLink inText to={path} go={onNavigate}>{facts ? `${plural(facts.calls, "call")}, started ${sayWhen(new Date(facts.started_at))}` : "Open session"}</InnerLink>
      {onOnly && <Button type="button" variant="link" className="px-0" onClick={() => onOnly(session)}>Show only this session</Button>}
    </div>
  );
}

function About({ item, onNavigate, onOnly }: { item: EventPage; onNavigate: Go; onOnly?: (session: string) => void }) {
  const { event } = item;
  return (
    <>
      <Fact label="Person">
        <Caller person={item.person} />
        {event.signed_in_email && event.signed_in_email !== event.user_email && <div className="text-xs text-muted-foreground">Signed in as {event.signed_in_email}</div>}
        {item.api_key && <div className="text-xs text-muted-foreground">API key “{item.api_key}”</div>}
      </Fact>
      {item.purpose && <Fact label="Purpose"><span className="whitespace-pre-wrap">{item.purpose}</span></Fact>}
      <Fact label="Tool">
        {item.title}{item.title !== item.tool && <> <span className="font-mono text-code text-muted-foreground">{item.tool}</span></>}
        {item.gone && <div className="text-xs text-muted-foreground">No longer available</div>}
      </Fact>
      {item.connection && <Fact label="Connection">{item.connection}</Fact>}
      <Fact label="Session"><Session item={item} onNavigate={onNavigate} onOnly={onOnly} /></Fact>
      {item.result === "worked" && <Fact label="Response size">{formatBytes(event.response_chars)}</Fact>}
    </>
  );
}

function Personas({ item: { event, persona } }: { item: EventPage }) {
  const all = event.personas ?? [];
  const names = all.join(", ") || persona;
  return (
    <>
      {names ? <div>{names}</div> : <Gap kind="none" />}
      {event.allowed_by && all.length > 1 && <div className="text-xs text-muted-foreground">Allowed by {event.allowed_by}</div>}
    </>
  );
}

function Technical({ item }: { item: EventPage }) {
  const { event } = item;
  return (
    <>
      <Fact label="Record ID"><CopyId id={item.id} what="the record ID" /></Fact>
      <Fact label="Persona"><Personas item={item} /></Fact>
      <Fact label="Source">{item.source_name}</Fact>
      {item.reason_name && <Fact label="Error type">{item.reason_name}</Fact>}
      <Fact label="Request size">{formatBytes(event.request_chars)}</Fact>
      <Fact label="Catalog descriptions">{item.background ? "Added" : "None"}</Fact>
      {event.transport && <Fact label="Received through">{event.transport.toUpperCase()}</Fact>}
    </>
  );
}

function RunAgain({ item, onNavigate }: { item: EventPage; onNavigate: Go }) {
  if (!CALLS.includes(item.event.event_kind ?? CALLS[0]!)) return null;
  const cannot = (item.gone && "this tool is no longer available.") || (item.event.arguments_not_kept && "the request was not recorded.");
  if (cannot) return <span className="text-xs text-muted-foreground">This call cannot be run again: {cannot}</span>;
  const path = runAgainPath(item.tool, item.id);
  return <Button asChild variant={item.result === "failed" ? "default" : "outline"}><a href={inBase(path)} onClick={openHere(() => onNavigate(path))}><Play aria-hidden />Open in “Try it”</a></Button>;
}

function recordOf(item: EventPage, onNavigate: Go, onOnly?: (session: string) => void): RecordShown {
  const waited = item.result === "waited";
  const moment = sayMomentInFull(new Date(item.at));
  const { word, tone } = RESULTS[item.result];
  return {
    id: item.id,
    icon: toolIcon(item.kind),
    title: item.connection ? `${item.title}, ${item.connection}` : item.title,
    word,
    tone,
    when: waited ? moment : `${moment} · ${sayDuration(item.took_ms)}`,
    hold: waited && <Hold item={item} onNavigate={onNavigate} />,
    reason: whyOf(item),
    actions: <RunAgain item={item} onNavigate={onNavigate} />,
    sent: item.event.parameters,
    notKept: item.event.arguments_not_kept && <ArgumentsNotKept connection={item.connection} />,
    connection: item.connection,
    about: <About item={item} onNavigate={onNavigate} onOnly={onOnly} />,
    technical: <Technical item={item} />,
  };
}

/** One recorded event beside its list: how it went and why, what was sent, and who made it. */
export function EventSheet({ item, load, onAgain, steps, onClose, onNavigate, onOnly }: ReturnType<typeof useEvent> & {
  onNavigate: Go;
  /** Narrows the list to the calls of the same session. */
  onOnly?: (session: string) => void;
}) {
  if (!item) return <ListSheet id="none" icon={toolIcon(undefined)} title="Event" what="This event" load={load} onAgain={onAgain} steps={steps} onClose={onClose}>{null}</ListSheet>;
  return <RecordDrawer record={recordOf(item, onNavigate, onOnly)} steps={steps} onClose={onClose} />;
}
