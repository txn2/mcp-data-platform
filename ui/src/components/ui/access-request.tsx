import { useRef, useState } from "react";
import { CircleCheck, User } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { toastWithUndo } from "@/api/changes";
import { Button } from "./button";
import { Form } from "./form";
import { Note, Say } from "./say";
import { TextAreaField } from "./text-field";
import { KindPicture, PersonPicture, When } from "./values";

export interface AskedAccess {
  id: string;
  name?: string;
  email: string;
  guest?: boolean;
  /** The persona of someone with an account. */
  persona?: string;
  /** What they ask for: "Asset" and its name. Leave it out on the thing's own page. */
  item?: { kind: string; name: string };
  at: string;
  message?: string;
  /** What they want to do with it: the answer to that stands first. */
  wanted?: "viewer" | "editor";
  /** The item was deleted. The request can only be declined. */
  gone?: boolean;
  /** It can only be opened to them, not edited: a site. */
  viewOnly?: boolean;
}

export type AccessDecision = "viewer" | "editor" | "decline";

interface Deciding {
  /** Settles once it is saved, with what takes it back, or is refused with the reason. */
  onDecide: (request: AskedAccess, decision: AccessDecision, why?: string) => Promise<{ undo?: () => Promise<unknown> } | void>;
  /** The person can be told why it was declined. */
  tellsWhy?: boolean;
}

const SHOWN = 10;
const called = (r: AskedAccess) => r.name || r.email;

/** Requests for access, each answered where it stands. */
export function AccessRequests({ requests, onDecide, tellsWhy, id, title, quiet = false }: Deciding & {
  id?: string;
  requests: AskedAccess[];
  title?: string;
  /** Says nothing when nobody waits, inside something else. */
  quiet?: boolean;
}) {
  const [all, setAll] = useState(false);
  const { list, decide } = useAnswered(requests, onDecide);
  const none = requests.length === 0;
  if (none && quiet) return null;
  return (
    <div ref={list} id={id} tabIndex={-1} className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 outline-none">
      <Above n={requests.length} title={title} />
      {none && !quiet && <Say icon={CircleCheck} title="No access requests">Requests for access to your items appear here.</Say>}
      <ul className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5" hidden={none}>
        {requests.slice(0, all ? undefined : SHOWN).map((r) => <Card key={r.id} r={r} onDecide={decide} tellsWhy={tellsWhy} />)}
      </ul>
      {requests.length > SHOWN && !all && <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => { setAll(true); list.current?.focus(); }}>Show all {requests.length}</Button>}
    </div>
  );
}

function Above({ n, title }: { n: number; title?: string }) {
  if (n === 0) return null;
  if (title) return <h3 className="font-semibold">{title} <span className="font-normal text-muted-foreground">{n} waiting</span></h3>;
  return <p className="text-xs text-muted-foreground">{n === 1 ? "1 person is waiting" : `${n} people are waiting`} for your answer. They will be notified of your decision.</p>;
}

/** Says what was decided. The card goes away, so the cursor moves to the next one. */
function useAnswered(requests: AskedAccess[], onDecide: Deciding["onDecide"]) {
  const list = useRef<HTMLDivElement>(null);
  const decide: Deciding["onDecide"] = async (r, decision, why) => {
    const at = requests.indexOf(r);
    const saved = await onDecide(r, decision, why);
    toastWithUndo(decision === "decline" ? `Declined. ${called(r)} was notified` : `${called(r)} can now ${decision === "editor" ? "edit" : "view"} it and was notified`, saved?.undo, () => undefined, "The request is open again");
    setTimeout(() => {
      if (document.activeElement !== document.body) return;
      const cards = list.current?.querySelectorAll("li") ?? [];
      (cards[Math.min(at, cards.length - 1)]?.querySelector<HTMLElement>("[data-slot=button]") ?? list.current)?.focus();
    });
  };
  return { list, decide };
}

function About({ r }: { r: AskedAccess }) {
  return (
    <div className="flex min-w-0 items-start gap-2.5">
      {r.guest ? <KindPicture icon={User} size="large" /> : <PersonPicture name={r.name} email={r.email} size="large" />}
      <div className="min-w-0 flex-1 wrap-anywhere">
        <div><b><bdi>{called(r)}</bdi></b> requests {r.wanted === "editor" ? "edit access" : "access"} to {r.item ? <b><bdi>{r.item.name}</bdi></b> : "this"}</div>
        <div className="text-xs text-muted-foreground">{r.item && `${r.item.kind}, `}<When at={r.at} />{r.guest ? ". Guest without an account" : r.persona && `. ${r.persona}`}</div>
      </div>
    </div>
  );
}

function Card({ r, onDecide, tellsWhy = false }: Deciding & { r: AskedAccess }) {
  const [declining, setDeclining] = useState(false);
  const [busy, setBusy] = useState<AccessDecision | "">("");
  const [failure, setFailure] = useState("");
  const decline = useRef<HTMLButtonElement>(null);
  const decide = async (decision: AccessDecision, why?: string) => {
    if (busy) return;
    setBusy(decision);
    setFailure("");
    try {
      await onDecide(r, decision, why);
    } catch (e) {
      setFailure(e instanceof Error && e.message ? e.message : "The connection was lost.");
    } finally {
      setBusy("");
    }
  };
  const stay = () => {
    setDeclining(false);
    setTimeout(() => decline.current?.focus());
  };
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 rounded-md border bg-card p-3.5">
      <About r={r} />
      {r.message ? <blockquote className="border-l-3 py-0.5 pl-3 whitespace-pre-wrap wrap-anywhere text-soft-foreground">{r.message}</blockquote> : <p className="text-xs text-muted-foreground">No message</p>}
      {declining ? (
        <Why busy={busy === "decline"} onDecline={(why) => void decide("decline", why)} onStay={stay} />
      ) : (
        <Answers r={r} busy={busy} decline={decline} tellsWhy={tellsWhy} onDecide={(d) => (d === "decline" && tellsWhy ? setDeclining(true) : void decide(d))} />
      )}
      {failure && <Note tone="error" title="Your decision could not be saved">{failure} The request is still open.</Note>}
    </li>
  );
}

function Answers({ r, busy, decline, tellsWhy, onDecide }: { r: AskedAccess; busy: AccessDecision | ""; decline: React.RefObject<HTMLButtonElement | null>; tellsWhy: boolean; onDecide: (decision: AccessDecision) => void }) {
  const answer = (decision: AccessDecision) => ({
    type: "button" as const,
    busy: busy === decision && "Saving…",
    disabled: busy !== "" && busy !== decision,
    onClick: () => onDecide(decision),
  });
  const edits = !r.guest && !r.viewOnly;
  // What was asked for is the one press that stands out.
  const look = (decision: AccessDecision) => ((edits ? (r.wanted ?? "viewer") : "viewer") === decision ? "default" : "outline");
  return (
    <div className="flex flex-wrap items-center gap-2">
      {r.gone && <p className="w-full text-soft-foreground">The item was deleted. The request can only be declined.</p>}
      {!r.gone && <Button variant={look("viewer")} {...answer("viewer")}>Allow viewing</Button>}
      {!r.gone && edits && <Button variant={look("editor")} {...answer("editor")}>Allow editing</Button>}
      <Button ref={decline} variant="ghost" {...answer("decline")}>{tellsWhy ? "Decline…" : "Decline"}</Button>
    </div>
  );
}

function Why({ busy, onDecline, onStay }: { busy: boolean; onDecline: (why: string) => void; onStay: () => void }) {
  const [why, setWhy] = useState("");
  const [asking, setAsking] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const started = useRef(false);
  const start = (el: HTMLDivElement | null) => {
    box.current = el;
    if (!el || started.current) return;
    started.current = true;
    el.querySelector("textarea")?.focus();
  };
  const stay = () => (why.trim() ? setAsking(true) : onStay());
  return (
    <div ref={start} className="rounded-md bg-muted p-3" onKeyDown={(e) => { if (e.key === "Escape" && !busy && !asking) { e.stopPropagation(); stay(); } }}>
      <Form onSubmit={() => { if (!busy) onDecline(why.trim()); }} className="gap-2.5">
        <TextAreaField label="Reason" help="Shown to the person who made the request." rows={2} max={500} value={why} onChange={setWhy} />
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" variant="destructive" busy={busy && "Saving…"}>Decline</Button>
          <Button type="button" variant="ghost" disabled={busy} onClick={stay}>Cancel</Button>
        </div>
      </Form>
      <ConfirmDialog open={asking} onOpenChange={setAsking} title="Discard your reason?" description="The request stays open." confirmLabel="Discard" cancelLabel="Keep editing" onConfirm={() => { setAsking(false); onStay(); }} />
    </div>
  );
}
