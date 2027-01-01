import { useCallback, useEffect, useRef, useState } from "react";
import {
  useDeleteThread,
  useDirectoryNames,
  useMarkReadAbout,
  useRequestValidation,
  useThread,
  useThreadEvents,
  useUndoStatusChange,
  useUpdateThread,
} from "@/api/portal/hooks";
import { useDiscussionPlace } from "@/api/portal/hooks/discussion";
import type { Thread, ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { useAuthStore } from "@/stores/auth";
import type { PanelSheetState } from "@/components/layout/PageArea";
import { toast } from "@/lib/toast";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { whyNot } from "@/lib/discussion";
import { readFailed } from "@/lib/readFailed";
import { Quote } from "./Quote";
import { targetOfThread } from "./targetFilter";
import { needsClosing, STATUS_LABEL } from "./meta";
import { sayTold } from "./told";
import { useGone } from "./useMarks";
import { lastSaid } from "./thread/captureContent";
import { CaptureInsightPanel } from "./thread/CaptureInsightPanel";
import { KnowledgeChainPanel } from "./thread/KnowledgeChainPanel";
import type { ComposerHandle } from "@/components/discussion/Composer";
import { ReplyComposer } from "./thread/ReplyComposer";
import { StatusMenu, undoableStatusEvent } from "./thread/StatusMenu";
import { linkTo, ThreadHeader } from "./thread/ThreadHeader";
import { countMessages, ThreadTimeline } from "./thread/ThreadTimeline";
import { ValidationPanel } from "./thread/ValidationPanel";

interface Props {
  threadId: string;
  canModerate: boolean;
  /** Left out where the panel shows only this. */
  onBack?: () => void;
  onDeleted: () => void;
  /** Set while the panel is a sheet under the item (#2705). */
  sheet?: PanelSheetState | null;
  onClose?: () => void;
  /** Offers no reply, edit or status change: the panel says why (#3575). */
  readOnly?: boolean;
}

type Viewer = ReturnType<typeof useAuthStore.getState>["user"];

function isThreadAuthor(me: Viewer, thread: Thread | undefined): boolean {
  const email = me?.email ?? "";
  return email !== "" && thread?.author_email === email;
}

// Capturing feedback as an insight requires apply_knowledge access (or admin),
// the same capability that reviews and applies it; mirrors the backend gate.
function canApplyKnowledge(me: Viewer): boolean {
  return me?.is_admin === true || (me?.tools ?? []).includes("apply_knowledge");
}

// useThreadPermissions resolves what the reader may do with this thread. The
// backend enforces all of it; these only decide what is offered. Who may
// change the status is the server's answer on the thread (#2908): its
// author, the item's owner or editor, an administrator, or on a General
// thread a person on the General feedback list.
function useThreadPermissions(thread: Thread | undefined, canModerate: boolean, readOnly?: boolean) {
  const me = useAuthStore((s) => s.user);
  const isAuthor = isThreadAuthor(me, thread);
  // A topic is closed, renamed and deleted on its own page (#3597).
  if (readOnly || thread?.project_id) return { isAuthor, mayModerate: false, mayChangeStatus: false, canApply: false, owns: false };
  const owns = canModerate || me?.is_admin === true;
  const mayModerate = owns || isAuthor;
  return {
    isAuthor,
    mayModerate,
    mayChangeStatus: mayModerate || thread?.permissions?.change_status === true,
    canApply: canApplyKnowledge(me),
    owns,
  };
}

/** Sending to Knowledge is offered only where the server takes it: a correction or a suggestion, not sent yet. */
function offersCapture(thread: Thread, canApply: boolean): boolean {
  if (thread.insight_id || !canApply) return false;
  return thread.kind === "correction" || thread.kind === "suggestion";
}

/** Whoever wrote a thread may delete it until someone has answered. Its owner always may. */
function mayDelete(rights: Rights, events: ThreadEvent[] | undefined): boolean {
  if (rights.owns) return true;
  return rights.mayModerate && rights.isAuthor && events !== undefined && countMessages(events) <= 1;
}

type Rights = ReturnType<typeof useThreadPermissions>;

/** useNow ticks every 15 seconds so an Undo goes away when its window ends. */
function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(t);
  }, []);
  return now;
}

/**
 * useStatusChange changes a thread's status and offers its Undo (#2532): a
 * notice saying what changed with an Undo, and the same Undo on the line the
 * change wrote, while the server would still allow it.
 */
function useStatusChange(threadId: string, events: ThreadEvent[] | undefined, author: string) {
  const update = useUpdateThread();
  const undo = useUndoStatusChange();
  const latestEvents = useRef(events);
  latestEvents.current = events;
  const myEmail = useAuthStore((s) => s.user?.email ?? "");
  const now = useNow();
  const undoableId = undoableStatusEvent(events, myEmail, now)?.id ?? null;
  const undoLatest = useCallback(() => {
    // The notice's Undo names no event: it takes back the newest change of
    // the reader's, read from the timeline as it now stands.
    const latest = undoableStatusEvent(latestEvents.current, myEmail, Date.now());
    if (latest) undo.mutate({ threadId, eventId: latest.id });
  }, [threadId, myEmail, undo]);
  // The notice says who is told and when: the undo window's close (#2908).
  const change = (status: ThreadStatus) =>
    update.mutate(
      { id: threadId, status },
      {
        onSuccess: (res) =>
          toast({ text: `Set to ${STATUS_LABEL[status]}. ${sayTold(res.status_notice, author)}`, undo: undoLatest }),
      },
    );
  return { update, undo, undoableId, change };
}

/** What a reader should know before the conversation: the passage it is about, who can see it, and what the owner is asked. */
function About({ thread }: { thread: Thread }) {
  return (
    <>
      <AboutPassage thread={thread} />
      {thread.title && !thread.project_id && <h3 className="font-semibold wrap-anywhere">{thread.title}</h3>}
      <p className="text-xs text-muted-foreground empty:hidden">
        {thread.visibility === "shared" && <b className="font-semibold">Visible to visitors with a link. </b>}
        {needsClosing(thread) && "The owner has to resolve it."}
      </p>
    </>
  );
}

function AboutPassage({ thread }: { thread: Thread }) {
  const quote = thread.anchor?.type === "text_quote" ? thread.anchor : undefined;
  const gone = useGone(quote);
  return quote ? <Quote text={quote.exact} whole gone={gone} /> : null;
}

/** Why someone who neither wrote a General thread nor runs the platform can change its status (#2908). */
function OnTheList({ thread, isAuthor }: { thread: Thread; isAuthor: boolean }) {
  const isAdmin = useAuthStore((s) => s.user?.is_admin === true);
  if (thread.target_type !== "standalone" || !thread.permissions?.change_status || isAuthor || isAdmin) return null;
  return <p className="text-xs text-muted-foreground" data-testid="general-list-note">You manage general feedback, so you can change the status.</p>;
}

const lastOf = (events: ThreadEvent[] | undefined, type: ThreadEvent["event_type"]) => {
  const found = (events ?? []).filter((e) => e.event_type === type);
  return found[found.length - 1];
};

/** What comes of a thread: whether it is fixed, and what became of it in Knowledge. */
function Outcome({ thread, events, rights, names, readOnly }: { thread: Thread; events: ThreadEvent[] | undefined; rights: Rights; names: Record<string, string>; readOnly?: boolean }) {
  const asker = askedBy(events);
  const waiting = thread.validation_state === "pending" && !readOnly;
  return (
    <>
      {thread.insight_id && <KnowledgeChainPanel threadId={thread.id} />}
      {waiting && rights.isAuthor && <ValidationPanel threadId={thread.id} askedBy={asker && nameOf(names, asker)} />}
      {waiting && !rights.isAuthor && <div data-testid="validation-waiting"><Note>Waiting for {nameOf(names, thread.author_email)} to confirm that it is resolved.</Note></div>}
    </>
  );
}

const nameOf = (names: Record<string, string>, email: string) => names[email.toLowerCase()] || email;

/** One conversation: what was said and decided, what came of it, and the box to answer in. */
export function ThreadDetail({ threadId, canModerate, onBack, onDeleted, sheet, onClose, readOnly }: Props) {
  const read = useThread(threadId);
  const thread = read.data;
  useMarkReadAbout(thread ? threadId : undefined);
  const box = useRef<HTMLDivElement>(null);
  const held = useRef(false);
  const loaded = thread !== undefined;
  // The title the cursor was on is drawn again once the thread is here.
  useEffect(() => {
    if (loaded && held.current && !box.current?.contains(document.activeElement)) box.current?.querySelector<HTMLElement>("[data-panel-title]")?.focus();
  }, [loaded]);
  return (
    <div ref={box} onFocus={() => { held.current = true; }} className="relative flex h-full min-h-0 flex-col">
      {thread ? (
        <Conversation key={thread.id} {...{ thread, canModerate, onBack, onDeleted, sheet, onClose, readOnly }} />
      ) : (
        <>
          <ThreadHeader mayModerate={false} onBack={onBack} sheet={sheet} onClose={onClose} />
          <div className="p-3 md:p-4">{readFailed(read) ? <NotLoaded small what="This conversation" onRetry={() => void read.refetch()} /> : <Loading />}</div>
        </>
      )}
    </div>
  );
}

/** Brings the last message above the reply box: once the box has grown, and
 * again once an on-screen keyboard has made the sheet smaller. */
function lastAboveBox(el: HTMLElement | null) {
  const toEnd = () => {
    const last = el?.querySelector('[data-testid="thread-timeline"] > :last-child');
    if (el && last) el.scrollTop += last.getBoundingClientRect().bottom - el.getBoundingClientRect().bottom;
  };
  requestAnimationFrame(toEnd);
  setTimeout(toEnd, 350);
}

/** Brings the newest message into view once the reader's own reply is there. */
function useFollow(count: number, onSheet: boolean) {
  const scroll = useRef<HTMLDivElement>(null);
  const following = useRef(false);
  useEffect(() => {
    if (!following.current || !scroll.current) return;
    following.current = false;
    scroll.current.scrollTop = scroll.current.scrollHeight;
  }, [count]);
  return { scroll, follow: () => { following.current = true; }, writing: () => { if (onSheet) lastAboveBox(scroll.current); } };
}

const askedBy = (events: ThreadEvent[] | undefined) => lastOf(events, "validation_request")?.author_email;

const peopleIn = (thread: Thread, events: ThreadEvent[] | undefined) => [thread.author_email, askedBy(events) ?? ""].filter(Boolean);

function Conversation({ thread, canModerate, onBack, onDeleted, sheet, onClose, readOnly }: Omit<Props, "threadId"> & { thread: Thread }) {
  const eventsRead = useThreadEvents(thread.id);
  const events = eventsRead.data;
  const names = useDirectoryNames(peopleIn(thread, events));
  const rights = useThreadPermissions(thread, canModerate, readOnly);
  const author = nameOf(names, thread.author_email);
  const status = useStatusChange(thread.id, events, author);
  const ask = useRequestValidation();
  const del = useDeleteThread();
  const [learning, setLearning] = useState(false);
  const reply = useRef<ComposerHandle>(null);
  const removes = useRemovesAny(thread, rights);
  const { scroll, follow, writing } = useFollow(events?.length ?? 0, !!sheet);
  const offers = offersOf(thread, events, rights, readOnly);
  const writes = offers.reply && !learning;

  return (
    <>
      <ThreadHeader
        thread={thread}
        mayModerate={rights.mayModerate}
        messages={countMessages(events)}
        {...{ onBack, sheet, onClose }}
        {...menuOf(offers, author, {
          remove: () => del.mutate(thread.id, { onSuccess: onDeleted }),
          learn: () => setLearning(true),
          ask: () => ask.mutate(thread.id),
        })}
        statusControl={rights.mayChangeStatus && <StatusMenu status={thread.status} disabled={status.update.isPending} onChange={status.change} />}
      />

      <div ref={scroll} className="grid min-h-0 flex-1 auto-rows-max grid-cols-[minmax(0,1fr)] gap-3.5 overflow-auto px-3 py-3 md:px-4" data-testid="thread-scroll">
        <About thread={thread} />
        <OnTheList thread={thread} isAuthor={rights.isAuthor} />
        <NotDone deleting={del.error} changing={[status.undo.error, status.update.error, ask.error]} />
        <Said thread={thread} read={eventsRead} removes={removes} status={status} readOnly={readOnly} onGone={onDeleted} onQuote={writes ? (text) => reply.current?.quote(text) : undefined} />
        <Outcome thread={thread} events={events} rights={rights} names={names} readOnly={readOnly} />
        {learning && <CaptureInsightPanel threadId={thread.id} text={lastSaid(thread.title, events)} onClose={() => setLearning(false)} />}
      </div>

      {writes && <ReplyComposer ref={reply} near={writersOf(events)} threadId={thread.id} thread={thread} after={newestOf(events)} mayResolve={rights.mayChangeStatus} onPosted={follow} onWrite={writing} />}
    </>
  );
}

/** Everybody who wrote, the last first, each once. */
const writersOf = (events: ThreadEvent[] = []) => [...new Set([...events].reverse().map((e) => e.author_email.toLowerCase()).filter(Boolean))];

/** The last message the reader has seen, so that an answer cannot pass one they have not. */
const newestOf = (events: ThreadEvent[] | undefined) => events?.[events.length - 1]?.id;

/** Whether the reader deletes what others wrote: whoever keeps the item, and a Lead of the project. */
function useRemovesAny(thread: Thread, rights: Rights): boolean {
  const place = useDiscussionPlace(targetOfThread(thread));
  return rights.owns || place?.leads === true;
}

/** What did not happen, and why. */
function NotDone({ deleting, changing }: { deleting: Error | null; changing: (Error | null)[] }) {
  return (
    <>
      {deleting && <Note tone="error">The message could not be deleted: {whyNot(deleting)}</Note>}
      {changing.map((error, i) => <NotChanged key={i} error={error} />)}
    </>
  );
}

/** The thread's menu, with only what this reader may do now. */
function menuOf(offers: ReturnType<typeof offersOf>, author: string, act: { remove: () => void; learn: () => void; ask: () => void }) {
  return {
    onDelete: offers.remove && act.remove,
    onLearn: offers.learn && act.learn,
    ask: offers.ask && { name: author, onAsk: act.ask },
  };
}

/** What the thread's menu offers this reader, beyond changing who sees it. */
const offersOf = (thread: Thread, events: ThreadEvent[] | undefined, rights: Rights, readOnly?: boolean) => ({
  reply: !readOnly,
  remove: mayDelete(rights, events),
  learn: events !== undefined && offersCapture(thread, rights.canApply),
  ask: !readOnly && thread.validation_state !== "pending" && thread.permissions?.request_validation === true,
});

const NotChanged = ({ error }: { error: Error | null }) => (error ? <Note tone="error">The message could not be changed: {whyNot(error)}</Note> : null);

/** The messages, or that they could not be read. */
function Said({ thread, read, removes, status, readOnly, onGone, onQuote }: { onQuote?: (text: string) => void; /** The reader may delete what others wrote. */ removes: boolean; /** The last message was deleted, and the conversation with it. */ onGone: () => void; thread: Thread; read: ReturnType<typeof useThreadEvents>; status: ReturnType<typeof useStatusChange>; readOnly?: boolean }) {
  if (readFailed(read)) return <NotLoaded small what="This conversation" onRetry={() => void read.refetch()} />;
  return (
    <ThreadTimeline
      onGone={onGone}
      events={read.data}
      isLoading={read.isLoading}
      {...(readOnly ? {} : { threadId: thread.id, canRemoveAny: removes, undoableId: status.undoableId, link: linkTo(thread), onQuote })}
      target={targetOfThread(thread)}
      onUndo={(eventId) => status.undo.mutate({ threadId: thread.id, eventId })}
      undoing={status.undo.isPending}
    />
  );
}
