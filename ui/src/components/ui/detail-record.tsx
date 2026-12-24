import * as React from "react";
import { ArrowDown, ArrowUp, type LucideIcon } from "lucide-react";

import { DrawerShell } from "@/components/patterns/DrawerShell";
import { asJson, firstLines, readsByName, sentByName, toCopy } from "@/lib/callRecord";
import type { Tone } from "@/lib/status";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { ShowAs, useCopyText } from "./document-parts";
import { Loading, NotLoaded, Note } from "./say";
import { Status } from "./status";
import { Fact, Facts } from "./values";

const REASON_LINES = 8;
const SENT_LINES = 200;
const VIEWS = [{ value: "plain", label: "Plain" }, { value: "json", label: "JSON" }] as const;
type View = (typeof VIEWS)[number]["value"];

/** The way through the list the record came from. */
export interface Neighbors {
  /** Counted from 0. */
  at: number;
  total: number;
  onStep: (by: 1 | -1) => void;
}

export interface RecordShown {
  id: string;
  icon: LucideIcon;
  /** What was done, and where: "Run a query, Warehouse". */
  title: string;
  /** From the shared list of status words. */
  word: string;
  /** For a word that is not on that list. */
  tone?: Tone;
  when: React.ReactNode;
  /** In place of a reason, when it has not run. */
  hold?: React.ReactNode;
  reason?: { title: string; text: string; refused?: boolean };
  /** What can be done with it, beside "Copy the reason". */
  actions?: React.ReactNode;
  sent?: Record<string, unknown>;
  /** Why there is nothing to show of what was sent. */
  notKept?: React.ReactNode;
  connection?: string;
  /** `Fact`s, most useful first. */
  about: React.ReactNode;
  technical: React.ReactNode;
}

/** A text of any length: its first lines, and the rest when asked. */
function LongText({ text, limit, label, className }: { text: string; limit: number; /** Makes it a place the keyboard can scroll. */ label?: string; className?: string }) {
  const [all, setAll] = React.useState(false);
  const box = React.useRef<HTMLPreElement>(null);
  const { shown, count, cut } = firstLines(text, limit);
  const showAll = () => {
    setAll(true);
    box.current?.focus();
  };
  return (
    <>
      <pre ref={box} tabIndex={label || all ? 0 : undefined} role={label ? "region" : undefined} aria-label={label} className={cn("whitespace-pre-wrap wrap-anywhere focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring", count > 1 ? "font-mono text-code" : "font-sans", className)}>{all ? text : shown}</pre>
      {cut && !all && <Button type="button" variant="link" className="px-0" onClick={showAll}>Show all {count.toLocaleString("en-US")} lines</Button>}
    </>
  );
}

const BLOCK = "max-h-[60vh] overflow-auto rounded-md border bg-background px-2.5 py-2";

function Section({ title, tools, children }: { title: string; tools?: React.ReactNode; children: React.ReactNode }) {
  return (
    <section aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <h3 className="font-semibold">{title}</h3>
      {tools && <div className="flex flex-wrap items-center gap-2">{tools}</div>}
      {children}
    </section>
  );
}

function WhatWasSent({ sent, connection, view, setView }: { sent: Record<string, unknown>; connection?: string; view: View; setView: (view: View) => void }) {
  const byName = readsByName(sent);
  const json = view === "json" || !byName;
  const text = asJson(sent);
  const best = toCopy(sent);
  const what = json ? "JSON" : best.what;
  const { button, refused } = useCopyText(json ? text : best.text, "what was sent", what ? `Copy ${what}` : "Copy");
  return (
    <Section title="What was sent" tools={<>{byName && <ShowAs label="What was sent, shown as" value={view} onChange={setView} options={[...VIEWS]} />}{button}</>}>
      {refused}
      {json ? (
        <LongText text={text} limit={SENT_LINES} label="What was sent" className={BLOCK} />
      ) : (
        <Facts>
          {sentByName(sent, connection).map((s) => <Fact key={s.label} label={s.label}>{s.block ? <pre className={cn(BLOCK, "font-mono text-code whitespace-pre-wrap wrap-anywhere")}>{s.text}</pre> : s.text}</Fact>)}
        </Facts>
      )}
    </Section>
  );
}

function Sent({ record, view, setView }: { record: RecordShown; view: View; setView: (view: View) => void }) {
  const has = record.sent && Object.keys(record.sent).length > 0;
  return (
    <>
      {record.notKept && <Section title="What was sent">{record.notKept}</Section>}
      {has && <WhatWasSent sent={record.sent!} connection={record.connection} view={view} setView={setView} />}
      {!has && !record.notKept && <Section title="What was sent"><p className="text-muted-foreground">Nothing was sent. This tool needs no details.</p></Section>}
    </>
  );
}

function Reason({ reason }: { reason: NonNullable<RecordShown["reason"]> }) {
  return (
    <Note tone={reason.refused ? "warn" : "error"} title={reason.title}>
      <LongText text={reason.text} limit={REASON_LINES} />
    </Note>
  );
}

function Actions({ record }: { record: RecordShown }) {
  const { button, refused } = useCopyText(record.reason?.text ?? "", "the reason", "Copy the reason");
  if (!record.reason && !record.actions) return null;
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2">{record.reason && button}{record.actions}</div>
      {refused}
    </div>
  );
}

function About({ record }: { record: RecordShown }) {
  const [more, setMore] = React.useState(false);
  return (
    <Section title="About this call">
      <Facts>{record.about}</Facts>
      <Button type="button" variant="link" className="w-fit px-0" aria-expanded={more} onClick={() => setMore(!more)}>{more ? "Hide" : "Show"} technical details</Button>
      {more && <Facts>{record.technical}</Facts>}
    </Section>
  );
}

const TYPING = "input:not([type=radio]), textarea, select, [contenteditable=true]";

/** J and K go through the list, as they do in mail. */
function useSteps(steps: Neighbors | undefined) {
  const latest = React.useRef(steps);
  React.useEffect(() => {
    latest.current = steps;
  });
  React.useEffect(() => {
    const press = (e: KeyboardEvent) => {
      const by = ({ j: 1, k: -1 } as const)[e.key as "j" | "k"];
      const now = latest.current;
      if (!by || !now || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.target instanceof HTMLElement && e.target.matches(TYPING)) return;
      if (now.at + by >= 0 && now.at + by < now.total) now.onStep(by);
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, []);
}

function Steps({ at, total, onStep, onClose }: Neighbors & { onClose: () => void }) {
  return (
    <div className="flex items-center gap-2">
      <Button type="button" variant="outline" reason={at === 0 && "This is the first one."} onClick={() => onStep(-1)}><ArrowUp />Previous</Button>
      <Button type="button" variant="outline" reason={at === total - 1 && "This is the last one."} onClick={() => onStep(1)}><ArrowDown />Next</Button>
      <span role="status" className="text-xs text-muted-foreground">{(at + 1).toLocaleString("en-US")} of {total.toLocaleString("en-US")}</span>
      <span className="ml-auto text-xs text-muted-foreground max-md:hidden">J and K also move</span>
      <Button type="button" variant="outline" className="ml-auto md:hidden" onClick={onClose}>Close</Button>
    </div>
  );
}

/**
 * One record of a list, whole: how it went and why first, then what was sent,
 * then the rest. It stays open while the reader goes through the list, and
 * keeps the way they chose to see what was sent.
 */
export function RecordDrawer({ record, steps, load, onRetry, onClose }: {
  record: RecordShown;
  steps?: Neighbors;
  /** Set while the record is on its way, or did not come. */
  load?: "loading" | "failed";
  onRetry?: () => void;
  onClose: () => void;
}) {
  const [view, setView] = React.useState<View>("plain");
  useSteps(steps);
  return (
    <DrawerShell title={record.title} icon={record.icon} onClose={onClose} readOnly footer={steps && <Steps {...steps} onClose={onClose} />}>
      {load === "loading" && <Loading />}
      {load === "failed" && <NotLoaded small what="This record" onRetry={onRetry} />}
      {!load && (
        <React.Fragment key={record.id}>
          <div className="flex flex-wrap items-baseline gap-x-2">
            <Status word={record.word} tone={record.tone} className="font-semibold" />
            <span className="text-xs text-muted-foreground">{record.when}</span>
          </div>
          {record.hold && <Note>{record.hold}</Note>}
          {record.reason && <Reason reason={record.reason} />}
          <Actions record={record} />
          <Sent record={record} view={view} setView={setView} />
          <About record={record} />
        </React.Fragment>
      )}
    </DrawerShell>
  );
}
