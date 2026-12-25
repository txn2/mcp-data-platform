import { useEffect, useRef, useState, type RefObject } from "react";
import { useMentionCandidates, useMentionEligibility, type MentionCandidate } from "@/api/portal/hooks";
import type { FeedbackTarget } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { FormatBar, MESSAGE_MAX_HEIGHT, MessageBox, type NamedPerson } from "@/components/ui/discussion";
import { showNumber } from "@/lib/quantity";
import { scanMentions } from "@/lib/mentions";
import { useAuthStore } from "@/stores/auth";
import { CommentBody } from "./CommentBody";

interface Props {
  target: FeedbackTarget;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  rows?: number;
  required?: boolean;
  className?: string;
  /** Adds the formatting buttons and Preview under the box. */
  tools?: boolean;
  /** Ctrl or Command with Enter. Without it, the form around the box is sent. */
  onSend?: () => void;
  "aria-label"?: string;
}

/** The composer grows with its text to this height, then scrolls (#2513). */
export const COMPOSER_MAX_HEIGHT_PX = MESSAGE_MAX_HEIGHT;

/** The most characters a message can have. */
export const LONGEST_MESSAGE = 2_000;
/** From here on, the count is shown. */
const NEARLY = 1_600;

const candidateName = (c: MentionCandidate) => [c.first_name, c.last_name].filter(Boolean).join(" ");
const toPerson = (c: MentionCandidate): NamedPerson => ({ email: c.email, name: candidateName(c) || undefined, note: c.confirmed ? undefined : "not signed in yet" });

/**
 * DeliveryHint says who the message will reach before it is sent. Someone the
 * item is not shared with by email gets no notification, and a person can only
 * fix that while still writing.
 */
function DeliveryHint({ willNotify, unreachable }: { willNotify: string[]; unreachable: string[] }) {
  return (
    <>
      {willNotify.length > 0 && <p className="text-xs text-muted-foreground wrap-anywhere">Notifying {willNotify.join(", ")}</p>}
      {unreachable.length > 0 && (
        <p className="text-xs text-warn wrap-anywhere">
          {unreachable.join(", ")} {unreachable.length === 1 ? "is" : "are"} not among the people this item is shared with by email,
          so they will not be notified. Share it with them first.
        </p>
      )}
    </>
  );
}

/** The people who can be named on a target, looked up once the typing pauses. */
export function useNamed(target: FeedbackTarget) {
  const [query, setQuery] = useState<string | null>(null);
  const [asked, setAsked] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setAsked(query ?? ""), 150);
    return () => clearTimeout(t);
  }, [query]);
  const { data } = useMentionCandidates(target, asked, query !== null);
  return { people: query === null ? [] : (data?.candidates ?? []).map(toPerson), onNaming: setQuery };
}

/** Who a message reaches. Naming yourself notifies nobody, so it is not reported on. */
function useReached(target: FeedbackTarget, value: string) {
  const mine = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const named = scanMentions(value).map((m) => m.email).filter((email) => email !== mine);
  const reached = useMentionEligibility(target, named);
  return { willNotify: named.filter((e) => reached[e] === true), unreachable: named.filter((e) => reached[e] === false) };
}

/**
 * MentionTextarea is where every feedback message is written. An @ offers the
 * people who can open the thread's target, so that whoever is offered is also
 * told. A name typed by hand that is not among them is posted as text, and the
 * line under the box says so.
 */
export function MentionTextarea({ target, value, onChange, placeholder, rows = 4, required, className, tools = false, onSend, "aria-label": label = "Message" }: Props) {
  const area = useRef<HTMLTextAreaElement>(null);
  const naming = useNamed(target);
  const reached = useReached(target, value);
  const [wanted, setWanted] = useState(false);
  // Once it is sent there is nothing to preview.
  const previewing = wanted && value.trim() !== "";
  if (wanted && !previewing) setWanted(false);
  const preview = (on: boolean) => {
    setWanted(on);
    if (!on) requestAnimationFrame(() => area.current?.focus());
  };
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      {previewing && <div className="min-h-16 rounded-md border px-3 py-2" data-testid="comment-preview"><CommentBody body={value} mentions={reached.willNotify} /></div>}
      <MessageBox
        areaRef={area}
        hidden={previewing}
        label={label}
        value={value}
        onChange={onChange}
        rows={rows}
        max={LONGEST_MESSAGE}
        required={required}
        placeholder={placeholder}
        naming={naming}
        onSend={onSend}
        className={className}
      />
      {tools && <Tools area={area} value={value} onChange={onChange} previewing={previewing} onPreview={preview} />}
      {value.length > NEARLY && <p className="text-right text-xs text-muted-foreground tabular-nums">{showNumber(value.length)} of {showNumber(LONGEST_MESSAGE)}</p>}
      <DeliveryHint {...reached} />
    </div>
  );
}

/** The formatting, and seeing the message as it will read. */
function Tools({ area, value, onChange, previewing, onPreview }: { area: RefObject<HTMLTextAreaElement | null>; value: string; onChange: (value: string) => void; previewing: boolean; onPreview: (on: boolean) => void }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-1">
      {previewing ? <span /> : <FormatBar area={area} value={value} onChange={onChange} names />}
      {value.trim() && <Button type="button" variant="ghost" className="text-link" onClick={() => onPreview(!previewing)}>{previewing ? "Keep writing" : "Preview"}</Button>}
    </div>
  );
}
