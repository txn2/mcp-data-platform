import { useState } from "react";
import { CircleX, Info, TriangleAlert } from "lucide-react";

import { useSignal, type Finding, type Health, type Session, type Signal } from "@/api/appdb/health";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Note } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { Few, withCount } from "@/pages/connections/parts";
import { upper } from "../words";
import { findingId, sayFinding, sessionsOf } from "./sayFindings";

interface Props {
  name: string;
  health: Health;
  go: (path: string) => void;
  /** The address of a part of the page. */
  partOf: (part: string) => string;
}

const FEW = 5;
const SIGNS = {
  critical: { icon: CircleX, look: "text-destructive", word: "Critical" },
  warning: { icon: TriangleAlert, look: "text-warn", word: "Warning" },
  info: { icon: Info, look: "text-muted-foreground", word: "" },
};

const QUESTIONS: Record<Signal, { title: string; text: (pid: number) => string; act: string; no: string; done: string }> = {
  cancel: {
    title: "Stop this query?", act: "Stop the query", no: "Let it run", done: "The query is stopped. Its session stays open.",
    text: (pid) => `The query of process ${pid} fails for the person or program that runs it. Its session stays open.`,
  },
  terminate: {
    title: "End this session?", act: "End the session", no: "Cancel", done: "The session is ended. What it had not saved is undone.",
    text: (pid) => `Process ${pid} loses its connection to the database. What it changed in its open transaction is undone. The program can connect again.`,
  },
};

const programOf = ({ application }: Session) => (application ? `program ${application}` : "a program without a name");
const runs = ({ state }: Session) => state === "active";

/** Stopping a query, or ending the session with it. It asks first: neither can be taken back. */
export function StopSession({ name, session, several = false }: { name: string; session: Session; several?: boolean }) {
  const [asked, setAsked] = useState<Signal | null>(null);
  const signal = useSignal(name);
  const stop = async (what: Signal) => {
    const { sent } = await signal.mutateAsync({ pid: session.pid, signal: what }).catch(() => {
      throw new Error("It was not stopped. The database did not answer. Try again.");
    });
    setAsked(null);
    toast({ text: sent ? QUESTIONS[what].done : "It had ended by itself already" });
  };
  if (!session.may_stop) return <p className="text-xs text-muted-foreground">The portal cannot stop {runs(session) ? "this query" : "this session"}. Its session is signed in as {session.user}, and the portal can stop only sessions of its own roles.</p>;
  return (
    <div className="flex flex-wrap gap-2">
      {runs(session) && <Button variant="outline" size="sm" onClick={() => setAsked("cancel")}>Stop the query…</Button>}
      <Button variant="outline" size="sm" onClick={() => setAsked("terminate")}>{several ? `End process ${session.pid}…` : "End the session…"}</Button>
      {asked && (
        <ConfirmDialog
          open
          onOpenChange={(open) => !open && setAsked(null)}
          title={QUESTIONS[asked].title}
          description={<><p>{QUESTIONS[asked].text(session.pid)}</p><p className="mt-1.5 text-xs wrap-anywhere text-muted-foreground">{upper(programOf(session))}, signed in as {session.user}</p></>}
          confirmLabel={QUESTIONS[asked].act}
          cancelLabel={QUESTIONS[asked].no}
          destructive
          onConfirm={() => stop(asked)}
        />
      )}
    </div>
  );
}

/** Who a session belongs to, and what it runs. */
function SessionPart({ name, session, held, several }: { name: string; session: Session; held?: boolean; several?: boolean }) {
  const [shown, setShown] = useState(false);
  const { user, pid, query } = session;
  const program = programOf(session);
  return (
    <div className="grid gap-1.5">
      <p className="text-xs wrap-anywhere text-muted-foreground">{held && "It is held by "}{held ? program : upper(program)}, signed in to the database as {user}, process {pid}</p>
      {query && (
        <div>
          <Button variant="link" size="sm" className="-ml-1 px-1" aria-expanded={shown} onClick={() => setShown(!shown)}>{runs(session) ? "The query" : "Its last query"}</Button>
          {shown && <pre className="max-h-60 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-code whitespace-pre-wrap wrap-anywhere">{query}</pre>}
        </div>
      )}
      <StopSession name={name} session={session} several={several} />
    </div>
  );
}

const PLACES = { maintenance: "Open Maintenance", migrations: "Open Migrations" };

/** Goes to the part of the page where the fix is made. */
const PlaceButton = ({ path, go, children }: { path: string; go: (path: string) => void; children: string }) => (
  <div><Button asChild variant="outline" size="sm"><a href={inBase(path)} onClick={openHere(() => go(path))}>{children}</a></Button></div>
);

function FindingItem({ finding, name, health, go, partOf }: Props & { finding: Finding }) {
  const { title, text, to } = sayFinding(finding, health);
  const { own, holders } = sessionsOf(finding, health);
  const { icon: Icon, look, word } = SIGNS[finding.level];
  return (
    <li className="flex gap-2.5 border-b py-2.5 last:border-b-0">
      <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", look)} />
      <div className="grid min-w-0 flex-1 gap-1.5">
        <h3 className="font-semibold wrap-anywhere">{word && <span className="sr-only">{word}: </span>}{title}</h3>
        {text && <p className="max-w-[80ch] wrap-anywhere">{text}</p>}
        {to && <PlaceButton path={`${partOf(to)}${to === "maintenance" && finding.table ? `?${new URLSearchParams({ table: finding.table })}` : ""}`} go={go}>{PLACES[to]}</PlaceButton>}
        {own && <SessionPart name={name} session={own} />}
        {holders.map((h) => <SessionPart key={h.pid} name={name} session={h} held several={holders.length > 1} />)}
      </div>
    </li>
  );
}

/** One list of what was found, the worst first. */
export function FindingsCard({ title, findings, ...props }: Props & { title: string; findings: Finding[] }) {
  if (findings.length === 0) return null;
  return (
    <Part title={withCount(title, findings.length)}>
      <Few items={findings} few={FEW} label={title} idOf={findingId}>{(f) => <FindingItem {...props} finding={f} />}</Few>
    </Part>
  );
}

/** Says which part could not be read, so that the rest is still believed. */
export function UnreadPart({ what, error }: { what: string; error: string }) {
  return <Note tone="warn" title={`${what} could not be checked.`}>{error && <>The database says: {error.replace(/\.?$/, ". ")}</>}The rest of this page is right.</Note>;
}
