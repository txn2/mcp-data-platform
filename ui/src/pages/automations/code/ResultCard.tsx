import { useEffect, useRef, type ReactNode } from "react";
import { CircleCheck, CircleX, LoaderCircle, TriangleAlert, X } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { Refusals } from "./Refusals";
import { stays } from "./codeWords";
import type { Outcome, Work } from "./useCode";
import { FormTried, Good, sayTried, Saved, TriedOne } from "./Results";

// What came of a check, a try or a save: beside the code, above it in a narrow window.

const TONES = {
  busy: { icon: LoaderCircle, ink: "animate-spin text-muted-foreground motion-reduce:animate-none", edge: "" },
  ok: { icon: CircleCheck, ink: "text-ok", edge: "border-ok" },
  warn: { icon: TriangleAlert, ink: "text-warn", edge: "border-warn" },
  bad: { icon: CircleX, ink: "text-destructive", edge: "border-destructive" },
};
export type Tone = keyof typeof TONES;

export interface ResultProps {
  one: One;
  outcome: Outcome;
  dirty: boolean;
  onLine: (from: number, to?: number) => void;
  onAgain: (work: Work) => void;
  onTry: (writes: boolean) => void;
  onSave: () => void;
  onClose: () => void;
}

const FAILED: Record<Work, string> = { check: "It was not checked", try: "It was not tried", save: "It was not saved" };
const BUSY_SERVER = 503;

function sayBusy(work: Work, library: boolean, writes?: boolean): [string, string] {
  if (work === "try") return [writes ? "Trying it and writing…" : "Trying it…", "It takes 60 seconds at most."];
  const does = library ? "It looks for mistakes and runs the tests." : "It looks for mistakes, runs the tests and compares the result with the last runs.";
  return work === "check" ? ["Checking…", `${does} Nothing is saved.`] : ["Checking before it is saved…", does];
}

interface Told {
  tone: Tone;
  title: string;
  body: ReactNode;
  actions?: ReactNode;
}

const TESTS_FAILED = new Set(["tests_failed", "too_little_tested"]);

function refused({ one, onLine, onAgain }: ResultProps, { refusals }: Extract<Outcome, { kind: "refused" }>): Told {
  const [first] = refusals;
  const showsTests = refusals.some((r) => TESTS_FAILED.has(r.why));
  return {
    tone: "bad",
    title: first?.title ?? "It cannot be saved",
    body: <><Refusals refusals={refusals} onLine={onLine} /><p className="text-muted-foreground">{stays(one)}.</p></>,
    actions: (
      <>
        {showsTests && <Button type="button" variant="outline" onClick={() => one.go(`${one.base}/${encodeURIComponent(one.id)}/tests?mine=1`)}>Show all tests</Button>}
        {first?.why === "no_tests" && !one.row.library && <Button type="button" variant="outline" onClick={() => onAgain("try")}>Try…</Button>}
      </>
    ),
  };
}

function failed({ dirty, onAgain }: ResultProps, { work, error }: Extract<Outcome, { kind: "failed" }>): Told {
  const { status, message } = (error ?? {}) as { status?: number; message?: string };
  if (work === "try" && status === BUSY_SERVER) {
    return { tone: "warn", title: "Four tries are running at the moment", body: <p>No more can run at the same time. Wait a moment and try again.</p>, actions: <Button type="button" variant="outline" onClick={() => onAgain("try")}>Try again…</Button> };
  }
  return {
    tone: "bad",
    title: FAILED[work],
    body: <p className="wrap-anywhere">{status ? message : "The connection dropped."} {dirty ? "Your changes are still here." : ""}</p>,
    actions: <Button type="button" variant="outline" onClick={() => onAgain(work)}>Try again</Button>,
  };
}

type Of<K extends Outcome["kind"]> = Extract<Outcome, { kind: K }>;

function good({ one, dirty, onSave }: ResultProps, { checked }: Of<"good">): Told {
  return {
    tone: "ok",
    title: dirty ? "It can be saved" : "No mistakes found",
    body: <Good one={one} checked={checked} dirty={dirty} />,
    actions: dirty && <Button type="button" onClick={onSave}>Save as version {sayCount(one.full.contract.version + 1)}</Button>,
  };
}

function saved({ one }: ResultProps, { saved: made }: Of<"saved">): Told {
  const runs = !one.row.library && !one.row.cannot_run;
  return {
    tone: made.handler_approval?.approved === false ? "warn" : "ok",
    title: `Version ${sayCount(made.version)} is saved`,
    body: <Saved one={one} saved={made} />,
    actions: runs && <Button type="button" variant="outline" onClick={() => one.ask("run")}>{one.full.contract.params?.length ? "Run it…" : "Run it now"}</Button>,
  };
}

function tried({ onLine, onTry }: ResultProps, o: Of<"tried" | "form">): Told {
  const { tone, title, stopped } = sayTried(o);
  return {
    tone, title,
    body: o.kind === "form" ? <FormTried form={o.tried} writes={o.writes} onLine={onLine} /> : <TriedOne tried={o.tried} writes={o.writes} onLine={onLine} />,
    actions: stopped && <Button type="button" variant="outline" onClick={() => onTry(true)}>Try again and write…</Button>,
  };
}

function tell(props: ResultProps): Told {
  const { outcome: o, one } = props;
  switch (o.kind) {
    case "busy": {
      const [title, text] = sayBusy(o.work, one.row.library, o.writes);
      return { tone: "busy", title, body: <p>{text}</p> };
    }
    case "refused": return refused(props, o);
    case "failed": return failed(props, o);
    case "good": return good(props, o);
    case "saved": return saved(props, o);
    default: return tried(props, o);
  }
}

/** The heading takes the cursor when the result is there, but not from somebody who is typing. */
function useTold(outcome: Outcome) {
  const head = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (!document.activeElement?.closest(".cm-editor")) head.current?.focus();
  }, [outcome]);
  return head;
}

export function ResultCard(props: ResultProps) {
  const { outcome, onClose } = props;
  const head = useTold(outcome);
  const { tone, title, body, actions } = tell(props);
  const { icon: Icon, ink, edge } = TONES[tone];
  return (
    <section aria-label="Result" className={cn("flex min-h-0 min-w-0 flex-col rounded-lg border bg-card", edge)}>
      <div className="flex items-start gap-2 border-b py-2 pr-2 pl-3">
        <Icon aria-hidden className={cn("mt-1.5 size-4.5 shrink-0", ink)} />
        <h3 ref={head} tabIndex={-1} aria-live="polite" className="min-w-0 flex-1 py-1 text-base font-semibold wrap-anywhere outline-none">{title}</h3>
        {tone !== "busy" && <IconButton label="Close the result" onClick={onClose}><X aria-hidden /></IconButton>}
      </div>
      <div className="grid min-h-0 grid-cols-[minmax(0,1fr)] content-start gap-3 overflow-y-auto p-3">
        {body}
        {actions && <div className="flex flex-wrap gap-2 empty:hidden">{actions}</div>}
      </div>
    </section>
  );
}
