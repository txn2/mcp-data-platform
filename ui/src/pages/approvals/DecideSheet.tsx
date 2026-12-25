import { useState, type ReactNode } from "react";
import { TriangleAlert } from "lucide-react";

import { answeredBefore, useAnswerRequest, type FirstAnswer, type RequestAnswer, type RequestPage } from "@/api/portal/hooks/requests";
import { ApiError } from "@/api/portal/client";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { DateTimeField } from "@/components/ui/date-field";
import { DialogClose } from "@/components/ui/dialog";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { homeZone, momentOf } from "@/lib/fieldTime";
import { sayDate, sayDateAndHour } from "@/lib/values";

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const MOST_DAYS = 90;
const NOTE_MAX = 2000;

type Till = "h1" | "day" | "d1" | "d7" | "own";

function endOf(till: Till, own: string): Date | null {
  const now = Date.now();
  if (till === "own") return momentOf(own, homeZone())?.at ?? null;
  if (till === "day") return new Date(new Date().setHours(24, 0, 0, 0));
  return new Date(now + { h1: HOUR, d1: DAY, d7: 7 * DAY }[till]);
}

const until = (till: Till) => `Until ${sayDateAndHour(endOf(till, "")!)}`;
const TILLS = (): { value: Till; label: string; help: string }[] => [
  { value: "h1", label: "1 hour", help: until("h1") },
  { value: "day", label: "The rest of today", help: "Until midnight" },
  { value: "d1", label: "24 hours", help: until("d1") },
  { value: "d7", label: "7 days", help: until("d7") },
  { value: "own", label: "Another time", help: `Up to ${MOST_DAYS} days from now` },
];

export interface Settled {
  page?: RequestPage;
  /** Somebody else was faster. `kept` is what the reader had written. */
  first?: FirstAnswer;
  kept: string;
  /** The request went with what it was about. */
  gone?: boolean;
}

export interface SheetsProps {
  page: RequestPage;
  /** Who asked, or "you". */
  who: string;
  note: string;
  onNote: (note: string) => void;
  onClose: () => void;
  onSettled: (settled: Settled) => void;
}

/** Sends the answer, and says what became of it: decided, too late, gone, or not sent. */
function useSending({ page, note, onSettled }: SheetsProps) {
  const answer = useAnswerRequest();
  const [failure, setFailure] = useState("");
  const send = (a: Omit<RequestAnswer, "id" | "note">) => {
    setFailure("");
    answer.mutate({ id: page.id, note: note.trim(), ...a }, {
      onSuccess: (now) => onSettled({ page: now, kept: "" }),
      onError: (error) => {
        const first = answeredBefore(error);
        if (first) return onSettled({ first, kept: note.trim() });
        if (error instanceof ApiError && error.status === 404) return onSettled({ gone: true, kept: note.trim() });
        setFailure(error instanceof Error ? error.message : "The connection dropped.");
      },
    });
  };
  return { send, failure, busy: answer.isPending };
}

const Foot = ({ busy, label, destructive = false }: { busy: string | false; label: string; destructive?: boolean }) => (
  <>
    <DialogClose asChild><Button type="button" variant="outline" disabled={busy !== false}>Cancel</Button></DialogClose>
    <Button type="submit" variant={destructive ? "destructive" : "default"} busy={busy}>{label}</Button>
  </>
);

const Failed = ({ what, why }: { what: string; why: string }) => <Note tone="error"><b>{what}</b> {why}</Note>;

export function ApproveSheet(props: SheetsProps) {
  const { page, who, note, onNote, onClose } = props;
  const { send, failure, busy } = useSending(props);
  const asked = page.request.calls_asked ?? 1;
  const [calls, setCalls] = useState<number | null>(asked);
  const [till, setTill] = useState<Till>("d1");
  const [own, setOwn] = useState("");
  const isCall = page.type === "call";
  const submit = () => send({ answer: "approve", ...(isCall && { calls: calls ?? asked, until: endOf(till, own)?.toISOString() }) });
  return (
    <Sheet
      open kind="small" title="Approve this?" about={page.asks} onClose={onClose} onSubmit={submit} busy={busy}
      dirty={note.trim() !== ""} question={KEPT}
      failure={failure && <Failed what="It was not approved." why={failure} />}
      footer={<Foot busy={busy && "Approving…"} label="Approve" />}
    >
      <Does sentences={page.words.approve} warning={page.words.warning} end="An approval cannot be undone." />
      {isCall && asked > 1 && <NumberField label="Calls to allow" value={calls} onChange={setCalls} min={1} max={asked} required help={`${who === "you" ? "You" : who} asked for ${asked}. You can allow fewer.`} />}
      {isCall && <RadioField label="Allowed for" value={till} onChange={setTill} options={TILLS()} required under={{ own: <Own value={own} onChange={setOwn} /> }} />}
      <TextAreaField label={`A note for ${who}`} rows={2} max={NOTE_MAX} value={note} onChange={onNote} help={who === "you" ? "It stays with the request." : `${who} can read it.`} />
    </Sheet>
  );
}

const KEPT = { title: "Close without answering?", text: "What you wrote stays here until you leave the page.", leave: "Close", stay: "Keep writing" };

function Own({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const last = new Date(Date.now() + MOST_DAYS * DAY);
  const late = (momentOf(value, homeZone())?.at ?? new Date(0)) > last;
  return (
    <div className="grid gap-1">
      <DateTimeField label="Until when" value={value} onChange={onChange} when="future" required />
      {late && <p role="alert" className="text-destructive">It can be up to {MOST_DAYS} days from now, until {sayDate(last)}.</p>}
    </div>
  );
}

/** What pressing the button does, before it is pressed. */
function Does({ sentences, warning, end }: { sentences: string[]; warning?: string; end: string }): ReactNode {
  return (
    <div className="grid gap-1.5">
      {sentences.map((s) => <p key={s}>{s}</p>)}
      <p className="flex items-start gap-1.5"><TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0 text-warn" /><span>{warning} {end}</span></p>
    </div>
  );
}

export function DeclineSheet(props: SheetsProps) {
  const { page, who, note, onNote, onClose } = props;
  const { send, failure, busy } = useSending(props);
  return (
    <Sheet
      open kind="small" title="Decline this?" about={page.asks} onClose={onClose} onSubmit={() => send({ answer: "decline" })} busy={busy}
      dirty={note.trim() !== ""} question={KEPT}
      failure={failure && <Failed what="It was not declined." why={failure} />}
      footer={<Foot busy={busy && "Declining…"} label="Decline" destructive />}
    >
      <p>{page.words.decline} This cannot be undone.</p>
      <TextAreaField label="Why not?" rows={3} max={NOTE_MAX} required missing="Say why, so that it can be done better next time." value={note} onChange={onNote} help={who === "you" ? "It stays with the request." : `${who} reads it. Say what would have to change.`} />
    </Sheet>
  );
}
