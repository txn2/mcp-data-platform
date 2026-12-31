import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { accessAnswered, answerAccess, type AccessAnswer, type AccessRequest } from "@/api/portal/hooks/accessRequests";
import { answerRequest, requestAnswered, type RequestAnswer, type RequestPage } from "@/api/portal/hooks/requests";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { asksPortal, queueName, sayWhyOn } from "@/lib/waiting";
import { inBase } from "@/lib/inApp";
import { openHere } from "@/components/ui/list-name";
import { sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { Actions, Small, Trouble, Why, Words } from "./parts";
import { useAnswer, useCursorHome, undoOf, type RowProps } from "./useAnswer";
import { WriteBox } from "./WriteBox";

const NOUNS: Record<string, string> = { asset: "asset", collection: "collection", prompt: "prompt", resource: "resource", site: "site" };

function sayAccess(r: AccessRequest, queued: boolean): string {
  if (r.target_type === "portal") return "requests more access to the portal.";
  if (r.target_type === "section") return `requests access to ${r.target_name || "a section of the portal"}.`;
  const asks = `requests permission to ${r.wanted === "editor" ? "edit" : "view"}`;
  const noun = NOUNS[r.target_type];
  return queued ? `${asks} this ${noun}. No owner of the ${noun} can answer.` : `${asks} your ${noun}.`;
}

/** Somebody asks to open something of the reader's, or for a part of the portal. */
export function AccessRow(props: RowProps) {
  const { entry, who, first: name, title, holder, onDone, onHold, onNavigate } = props;
  const r = entry.record as AccessRequest;
  const qc = useQueryClient();
  const { busy, failure, first, run, clear } = useAnswer(props);
  const [declining, setDeclining] = useState(false);
  useCursorHome(title, declining);
  const open = (on: boolean) => {
    clear();
    setDeclining(on);
    onHold(on);
  };
  const answer = (decision: AccessAnswer["decision"], reason?: string) =>
    run(decision, async () => {
      const { undo } = await answerAccess({ id: r.id, decision, reason });
      accessAnswered(qc);
      return { text: sayAnswer(decision, who, Boolean(reason)), undo: undoOf(undo) };
    }, Boolean(reason));
  const close = () => {
    open(false);
    if (first) onDone({ text: first.text, other: true });
  };
  return (
    <>
      <Why who={who}>{sayAccess(r, entry.waits_on?.why === "queue")}</Why>
      {r.message && <Words text={r.message} />}
      {r.gone && <Small>The item was deleted, so you can only decline this request.</Small>}
      {declining ? (
        <WriteBox label={`Reason (sent to ${name})`} help="Optional." optional max={500} send="Decline" sending="Declining…" destructive busy={busy !== ""} failure={failure} first={first} over={first !== null} onSend={(why) => void answer("decline", why)} onClose={close} />
      ) : (
        <>
          <Trouble failure={failure} first={null} />
          <Actions>
            {asksPortal(r) ? <Persona r={r} name={name} busy={busy} onAnswer={() => void answer("grant")} onNavigate={onNavigate} /> : <Let r={r} busy={busy} onAnswer={(d) => void answer(d)} />}
            <Button type="button" variant="outline" disabled={busy !== ""} onClick={() => open(true)}>Decline…</Button>
            {holder}
          </Actions>
        </>
      )}
    </>
  );
}

function sayAnswer(decision: AccessAnswer["decision"], who: string, why: boolean): string {
  if (decision === "decline") return `Declined. ${who} was notified${why ? " with your reason" : ""}.`;
  if (decision === "grant") return `${who} was notified that access was granted.`;
  return `${who} can now ${decision === "editor" ? "edit" : "view"} it and was notified.`;
}

/** What was asked for is the one press that stands out. */
function Let({ r, busy, onAnswer }: { r: AccessRequest; busy: string; onAnswer: (decision: "viewer" | "editor") => void }) {
  if (r.gone) return null;
  const edits = r.target_type !== "site";
  const asked = edits && r.wanted === "editor" ? "editor" : "viewer";
  const button = (decision: "viewer" | "editor", label: string) => (
    <Button type="button" variant={asked === decision ? "default" : "outline"} busy={busy === decision && "Saving…"} disabled={busy !== ""} onClick={() => onAnswer(decision)}>{label}</Button>
  );
  return <>{button("viewer", "Allow viewing")}{edits && button("editor", "Allow editing")}</>;
}

/** A part of the portal comes with a persona, which is given on the person's own page. */
function Persona({ r, name, busy, onAnswer, onNavigate }: { r: AccessRequest; name: string; busy: string; onAnswer: () => void; onNavigate: (path: string) => void }) {
  const at = `/admin/users/${encodeURIComponent(r.requester_email)}`;
  return (
    <>
      <Small>Update the access of {name} first, then confirm here to notify them.</Small>
      <span className="w-full max-md:hidden" />
      <Button asChild><a href={inBase(at)} onClick={openHere(() => onNavigate(at))}>Open user</a></Button>
      <Button type="button" variant="outline" busy={busy === "grant" && "Saving…"} disabled={busy !== ""} onClick={onAnswer}>Confirm access granted</Button>
    </>
  );
}

/** What an approval in the list carries: the request itself, with its sentences beside it. */
type Asked = RequestPage["request"] & Pick<RequestPage, "asks" | "type" | "facts" | "words">;

const sayDone = (page: RequestPage, who: string) => {
  const outcome = page.words.outcome ? ` ${page.words.outcome}` : "";
  return page.status === "approved" ? `Approved. ${who} was notified.${outcome}` : `Declined. ${who} was notified with your reason.`;
};

// Another time is chosen on the request's own page.
const DAY = 86_400_000;
const sayUntil = (sentence: string) => sentence.replace("until the time you choose", "for the next 24 hours");

/** Somebody waits for a yes. What it does stands in the row, so that it can be decided there. */
export function ApprovalRow(props: RowProps) {
  const { entry, who, first: name, title, holder, onDone, onHold } = props;
  const r = entry.record as Asked;
  const qc = useQueryClient();
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const { busy, failure, first, run, clear } = useAnswer(props);
  const [open, setOpen] = useState<"" | "see" | "decline">("");
  useCursorHome(title, open);
  const show = (what: typeof open) => {
    clear();
    setOpen(what);
    onHold(what !== "");
  };
  const answer = (how: RequestAnswer["answer"], note?: string) =>
    run(how, async () => {
      const until = how === "approve" && r.type === "call" ? new Date(Date.now() + DAY).toISOString() : undefined;
      const page = await answerRequest({ id: entry.id, answer: how, note, until });
      requestAnswered(qc, page);
      return { text: sayDone(page, who) };
    }, Boolean(note));
  const close = () => {
    show("");
    if (first) onDone({ text: first.text, other: true });
  };
  const named = (r.approvers ?? []).map((a) => a.toLowerCase());
  if (open === "decline") {
    return <WriteBox label={`Reason (sent to ${name})`} help="Sent to the person who asked. Say what should change." missing="Enter a reason." max={2000} send="Decline" sending="Declining…" destructive busy={busy !== ""} failure={failure} first={first} over={first !== null} onSend={(why) => void answer("decline", why)} onClose={close} />;
  }
  return (
    <>
      <Asks entry={entry} who={who} agent={Boolean(r.by_agent)} me={me} />
      {r.reason && <Words text={r.reason} />}
      {open === "see" && <What {...props} r={r} others={named.filter((a) => a !== me)} />}
      <Trouble failure={failure} first={null} />
      <Actions>
        {open === "" ? <Button type="button" onClick={() => show("see")}>Preview</Button> : <Decide blocked={Boolean(r.words.blocked)} busy={busy} onApprove={() => void answer("approve")} onDecline={() => show("decline")} />}
        {open === "" && holder}
        {open === "see" && <Whole id={entry.id} onNavigate={props.onNavigate} />}
      </Actions>
    </>
  );
}

/** Who asks, and why it waits on the reader. */
function Asks({ entry: { waits_on: on, asked_by }, who, agent, me }: { entry: RowProps["entry"]; who: string; agent: boolean; me: string }) {
  if (asked_by?.toLowerCase() === me) return <OwnRequest on={on} agent={agent} me={me} />;
  if (on?.queue) return <Why who={who} agent={agent}>requests approval. {on.queue === "administrators" ? "Any administrator can decide." : `Anyone with the persona ${queueName(on.queue)} can decide.`}</Why>;
  return <Why who={who} agent={agent}>requests your approval.{on?.why === "owner" && ` ${sayWhyOn(on, me)}`}</Why>;
}

/** A request of the reader's own, by their assistant or by themselves. */
function OwnRequest({ on, agent, me }: { on: RowProps["entry"]["waits_on"]; agent: boolean; me: string }) {
  const why = on?.why === "asked" ? "You can decide it." : on && sayWhyOn(on, me);
  return <p>{agent ? "Your assistant requests your approval." : "You requested this."} {why}</p>;
}

function Decide({ blocked, busy, onApprove, onDecline }: { blocked: boolean; busy: string; onApprove: () => void; onDecline: () => void }) {
  return (
    <>
      {!blocked && <Button type="button" busy={busy === "approve" && "Saving…"} onClick={onApprove}>Approve</Button>}
      <Button type="button" variant="outline" disabled={busy !== ""} onClick={onDecline}>Decline…</Button>
    </>
  );
}

function Whole({ id, onNavigate }: { id: string; onNavigate: (path: string) => void }) {
  const at = `/approvals/${encodeURIComponent(id)}`;
  return <Button asChild variant="link"><a href={inBase(at)} onClick={openHere(() => onNavigate(at))}>View details</a></Button>;
}

function sayOthers(others: string[], nameOf: RowProps["nameOf"]): string {
  if (others.length === 0) return "Any administrator can also decide. The first decision applies.";
  const names = others.slice(0, 2).map(nameOf);
  const rest = others.length - names.length;
  return `${names.join(rest ? ", " : " and ")}${rest ? ` and ${rest} more` : ""} can also decide. The first decision applies.`;
}

/** What a yes does, and what cannot be taken back. */
function What({ r, others, nameOf }: RowProps & { r: Asked; others: string[] }) {
  const { approve, warning, blocked } = r.words;
  return (
    <div className="grid gap-1.5 rounded-md bg-muted p-3">
      {blocked ? <Note tone="warn" title={blocked}>The item no longer exists, so you can only decline this request.</Note> : approve.map((s) => <p key={s}>{sayUntil(s)}</p>)}
      {warning && !blocked && <Note tone="warn">{warning}</Note>}
      <Small>{sayOthers(others, nameOf)}{r.expires_at && ` The approval expires ${sayWhen(new Date(r.expires_at))}.`}{!blocked && " An approval cannot be undone."}</Small>
    </div>
  );
}
