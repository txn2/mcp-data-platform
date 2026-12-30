import { useState } from "react";
import type { FeedbackTarget, ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { useDirectoryNames } from "@/api/portal/hooks";
import { CommentCard, type CardProps } from "@/components/discussion/CommentCard";
import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useAuthStore } from "@/stores/auth";
import { plural } from "@/lib/values";
import { useWorkRefs } from "../MentionTextarea";
import { STATUS_LABEL } from "../meta";
import { isStatusEvent } from "./StatusMenu";

/** Up to here a conversation is shown whole. Beyond it, the first message and the last ones. */
const WHOLE = 12;
const LAST = 10;

/** What became of the thread in Knowledge is said once, under the conversation. */
const SAID_ELSEWHERE = new Set(["insight_linked", "changeset_linked"]);

const DEEDS: Record<string, string> = { approval: "approved this", rejection: "declined this", rating: "rated this", validation_request: "asked for confirmation of the fix" };

function statusDeed(e: ThreadEvent): string {
  const next = e.metadata?.["new_status"] as ThreadStatus | undefined;
  if (next === "resolved" || (!next && e.event_type === "resolution")) return "resolved this";
  return next ? `set this to ${STATUS_LABEL[next] ?? next}` : "changed the status";
}

/** What a person did, where it is not a message. */
function deed(e: ThreadEvent): string {
  if (isStatusEvent(e)) return statusDeed(e);
  if (e.event_type === "visibility_change") return e.metadata?.["to"] === "shared" ? "made this visible to visitors" : "hid this from visitors";
  return DEEDS[e.event_type] ?? "changed this";
}

const SAYS = new Set(["comment", "approval", "rejection", "rating"]);
/** A message has a card. A decision without words is a line between them. */
const isMessage = (e: ThreadEvent) => e.event_type === "comment" || (SAYS.has(e.event_type) && Boolean(e.body?.trim() || e.files?.length)) || e.event_type === "rating";

interface TimelineProps {
  events: ThreadEvent[] | undefined;
  isLoading: boolean;
  /** Left out where the thread is only read. */
  threadId?: string;
  target: FeedbackTarget;
  /** The way to this conversation, where it can be copied. */
  link?: string;
  /** Puts a message into the reply box as a quote. */
  onQuote?: (text: string) => void;
  /** Whether the reader may delete what others wrote. */
  canRemoveAny?: boolean;
  /** The status change the reader can still take back. */
  undoableId?: string | null;
  onUndo?: (eventId: string) => void;
  undoing?: boolean;
  /** The last message was deleted, and the conversation with it. */
  onGone?: () => void;
}

/**
 * ThreadTimeline is what was said and decided, in order (#2532). A message is
 * the comment every discussion of the portal shows (#3596).
 */
export function ThreadTimeline({ events, isLoading, ...rest }: TimelineProps) {
  const [all, setAll] = useState(false);
  const mine = (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();
  const shown = (events ?? []).filter((e) => !SAID_ELSEWHERE.has(e.event_type));
  const names = useDirectoryNames(peopleOf(shown));
  const refs = useWorkRefs(rest.target);
  const fold = !all && shown.length > WHOLE;
  const hidden = shown.length - 1 - LAST;
  const answers = shown.filter((e) => isMessage(e) && !e.deleted_at).length - 1;

  const row = (e: ThreadEvent, first: boolean) => {
    const email = e.author_email.toLowerCase();
    if (isMessage(e)) return <Message key={e.id} event={e} names={names} refs={refs} answers={first ? answers : 0} {...rest} />;
    const name = mine !== "" && email === mine ? "You" : names[email] || e.author_email;
    if (e.event_type === "validation_result") return <Answer key={e.id} event={e} name={name} />;
    return <Line key={e.id} event={e} name={name} onUndo={rest.undoableId === e.id ? rest.onUndo : undefined} undoing={rest.undoing} />;
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5" data-testid="thread-timeline">
      {isLoading && <Loading />}
      {fold ? (
        <>
          {row(shown[0]!, true)}
          <Button type="button" variant="ghost" className="w-fit text-link" onClick={() => setAll(true)}>Show {plural(hidden, "earlier reply", "earlier replies")}</Button>
          {shown.slice(-LAST).map((e) => row(e, false))}
        </>
      ) : shown.map((e, i) => row(e, i === 0))}
    </div>
  );
}

/** Everybody who wrote or reacted. */
const peopleOf = (events: ThreadEvent[]) => events.flatMap((e) => [e.author_email, ...(e.reactions ?? []).flatMap((r) => r.by)]).filter(Boolean);

type MessageProps = Omit<TimelineProps, "events" | "isLoading" | "undoableId" | "onUndo" | "undoing"> & Pick<CardProps, "event" | "names" | "refs" | "answers">;

const Message = ({ threadId, canRemoveAny, ...card }: MessageProps) => <CommentCard {...card} thread={threadId ?? ""} locked={threadId === undefined} leads={canRemoveAny} />;

/** What was decided, between the messages, with its Undo while there is one. */
function Line({ event: e, name, onUndo, undoing }: { event: ThreadEvent; name: string; onUndo?: (eventId: string) => void; undoing?: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground" data-testid={`timeline-line-${e.id}`}>
      <span className="wrap-anywhere"><bdi>{name}</bdi> {deed(e)} · <When at={e.created_at} /></span>
      {onUndo && <Button type="button" variant="link" disabled={undoing} onClick={() => onUndo(e.id)}>Undo</Button>}
    </div>
  );
}

/** Whether what was wrong is fixed, by whoever said it was wrong (#603). */
function Answer({ event: e, name }: { event: ThreadEvent; name: string }) {
  if (e.metadata?.["result"] === "disputed") return <Note tone="warn" title={`${name} reported that this is not fixed.`}>{e.body && <>“{e.body}”</>}</Note>;
  return <Note>{name} confirmed that this is fixed.</Note>;
}

/** How many messages a thread has, not counting deleted ones. */
export const countMessages = (events: ThreadEvent[] | undefined): number => (events ?? []).filter((e) => isMessage(e) && !e.deleted_at).length;
