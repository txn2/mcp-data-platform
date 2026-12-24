import { useCallback, useEffect, useRef, useState } from "react";
import {
  useMarkReadAbout,
  useRequestValidation,
  useThread,
  useThreadEvents,
  useUndoStatusChange,
  useUpdateThread,
  useDeleteThread,
} from "@/api/portal/hooks";
import type { Thread, ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { useAuthStore } from "@/stores/auth";
import type { PanelSheetState } from "@/components/layout/PageArea";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { toldText } from "@/components/inbox/waitingText";
import { ShareToast, useShareToast } from "@/components/share/ShareToast";
import { targetOfThread } from "./targetFilter";
import { STATUS_LABEL } from "./meta";
import { CaptureInsightPanel } from "./thread/CaptureInsightPanel";
import { KnowledgeChainPanel } from "./thread/KnowledgeChainPanel";
import { ReplyComposer } from "./thread/ReplyComposer";
import { StatusMenu, undoableStatusEvent } from "./thread/StatusMenu";
import { DeleteThreadDialog } from "./thread/DeleteThreadDialog";
import { ThreadHeader, ThreadSubject } from "./thread/ThreadHeader";
import { ThreadTimeline } from "./thread/ThreadTimeline";
import { ValidationPanel } from "./thread/ValidationPanel";

interface Props {
  threadId: string;
  canModerate: boolean;
  onBack: () => void;
  onDeleted: () => void;
  // sheet is set while the panel is a sheet under the item (#2705): the
  // thread's row is the panel's header, the subject, panels and comments
  // scroll as one surface, and the reply box waits as one "Reply…" row.
  sheet?: PanelSheetState | null;
  onClose?: () => void;
  // readOnly offers no reply, edit or status change: the panel says why (#3575).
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
  if (readOnly) return { isAuthor, mayModerate: false, mayChangeStatus: false, canApply: false };
  const mayModerate = canModerate || me?.is_admin === true || isAuthor;
  return {
    isAuthor,
    mayModerate,
    mayChangeStatus: mayModerate || thread?.permissions?.change_status === true,
    canApply: canApplyKnowledge(me),
  };
}

/** askedAt is when the waiting validation request was made: the last one on the timeline. */
function askedAt(events: ThreadEvent[] | undefined): string {
  const asked = [...(events ?? [])].reverse().find((e) => e.event_type === "validation_request");
  return asked ? new Date(asked.created_at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }) : "";
}

/**
 * ValidationAsk is asking the author to confirm a resolution, from the thread
 * (#2908), and, once asked, who it waits on. The server refuses asking
 * someone who can no longer open what the thread is about, and says so.
 */
function ValidationAsk({ thread, events, isAuthor }: { thread: Thread; events: ThreadEvent[] | undefined; isAuthor: boolean }) {
  const ask = useRequestValidation();
  if (thread.validation_state === "pending" && !isAuthor) {
    const at = askedAt(events);
    return (
      <p className="border-b bg-muted/40 px-3 py-2 text-xs text-muted-foreground" data-testid="validation-waiting">
        Waiting for {thread.author_email} to validate{at ? `, asked at ${at}` : ""}. It is in their Waiting on you list.
      </p>
    );
  }
  if (!thread.permissions?.request_validation) return null;
  return (
    <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
      <Button size="xs" variant="outline" disabled={ask.isPending} onClick={() => ask.mutate(thread.id)}>
        Ask {thread.author_email} to validate
      </Button>
      {ask.error && (
        <p role="alert" className="text-xs text-destructive">
          {ask.error.message}
        </p>
      )}
    </div>
  );
}

// Capturing is offered only where it can land: an unlinked correction or
// suggestion, to someone who can apply knowledge.
function offersCapture(thread: Thread, canApply: boolean): boolean {
  if (thread.insight_id || !canApply) return false;
  return thread.kind === "correction" || thread.kind === "suggestion";
}

/**
 * GeneralListNote says why a person on the General feedback list can change a
 * General thread's status (#2908); an administrator or the author knows why.
 */
function GeneralListNote({ thread, isAuthor }: { thread: Thread; isAuthor: boolean }) {
  const isAdmin = useAuthStore((s) => s.user?.is_admin === true);
  const onList = thread.target_type === "standalone" && thread.permissions?.change_status === true;
  if (!onList || isAuthor || isAdmin) return null;
  return (
    <p className="border-b px-3 py-2 text-xs text-muted-foreground" data-testid="general-list-note">
      You are on the General feedback list, so you can change its status.
    </p>
  );
}

/** ThreadPanels is what may be done with the thread beyond replying: capture
 * it as an insight, follow the knowledge it led to, or validate it. */
function ThreadPanels({
  thread,
  events,
  loading,
  canApply,
  isAuthor,
  readOnly,
}: {
  thread: Thread;
  events: ThreadEvent[] | undefined;
  loading: boolean;
  canApply: boolean;
  isAuthor: boolean;
  readOnly?: boolean;
}) {
  if (readOnly) return thread.insight_id ? <KnowledgeChainPanel threadId={thread.id} insightId={thread.insight_id} /> : null;
  return (
    <>
      <GeneralListNote thread={thread} isAuthor={isAuthor} />
      {offersCapture(thread, canApply) && (
        <CaptureInsightPanel key={thread.id} threadId={thread.id} title={thread.title} events={events} loading={loading} />
      )}
      {thread.insight_id && <KnowledgeChainPanel threadId={thread.id} insightId={thread.insight_id} />}
      {thread.validation_state === "pending" && isAuthor && <ValidationPanel threadId={thread.id} />}
      <ValidationAsk thread={thread} events={events} isAuthor={isAuthor} />
    </>
  );
}

/** scrollToEnd brings the newest comment's last lines above the reply box:
 * once the box has opened, and again once an on-screen keyboard has shrunk
 * the sheet. It aligns the last comment, not the end of the surface, since on
 * a sheet what may be done with the thread follows the comments. */
function scrollToEnd(el: HTMLElement | null) {
  const toEnd = () => {
    if (!el) return;
    const last = el.querySelector('[data-testid="thread-timeline"] > :last-child');
    if (!last) {
      el.scrollTop = el.scrollHeight;
      return;
    }
    el.scrollTop += last.getBoundingClientRect().bottom - el.getBoundingClientRect().bottom;
  };
  requestAnimationFrame(toEnd);
  setTimeout(toEnd, 350);
}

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
function useStatusChange(threadId: string, events: ThreadEvent[] | undefined, thread: Thread | undefined) {
  const update = useUpdateThread();
  const undo = useUndoStatusChange();
  const latestEvents = useRef(events);
  latestEvents.current = events;
  const myEmail = useAuthStore((s) => s.user?.email ?? "");
  const toast = useShareToast();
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
          toast.show(`${STATUS_LABEL[status]}. ${toldText(res.status_notice, thread?.author_email ?? "")}`, undoLatest),
      },
    );
  return { update, undo, toast, undoableId, change };
}

/** timelineRights is what the reader may do on the timeline: nothing when it is only read. */
function timelineRights<T extends object>(readOnly: boolean | undefined, rights: T): Partial<T> {
  return readOnly ? {} : rights;
}

/** Reply is the reply box, absent where the discussion is only read. */
function Reply({ readOnly, ...props }: React.ComponentProps<typeof ReplyComposer> & { readOnly?: boolean }) {
  return readOnly ? null : <ReplyComposer {...props} />;
}

export function ThreadDetail({ threadId, canModerate, onBack, onDeleted, sheet, onClose, readOnly }: Props) {
  const { data: thread } = useThread(threadId);
  useMarkReadAbout(thread ? threadId : undefined);
  const { data: events, isLoading } = useThreadEvents(threadId);
  const del = useDeleteThread();
  const [askingDelete, setAskingDelete] = useState(false);
  const { isAuthor, mayModerate, mayChangeStatus, canApply } = useThreadPermissions(thread, canModerate, readOnly);
  const isAdmin = useAuthStore((s) => s.user?.is_admin === true);
  const status = useStatusChange(threadId, events, thread);
  const scrollRef = useRef<HTMLDivElement>(null);

  if (!thread) {
    return <div className="p-4 text-sm text-muted-foreground">Loading…</div>;
  }

  return (
    <div className="relative flex h-full flex-col">
      <ThreadHeader
        thread={thread}
        mayModerate={mayModerate}
        deleting={del.isPending}
        onBack={onBack}
        onDelete={() => setAskingDelete(true)}
        statusControl={
          mayChangeStatus ? (
            <StatusMenu status={thread.status} disabled={status.update.isPending} onChange={status.change} />
          ) : undefined
        }
        sheet={sheet}
        onClose={onClose}
      />
      {askingDelete && (
        <DeleteThreadDialog
          thread={thread}
          events={events}
          deleting={del.isPending}
          failed={del.isError}
          onClose={() => {
            setAskingDelete(false);
            del.reset();
          }}
          onConfirm={() => del.mutate(threadId, { onSuccess: onDeleted })}
        />
      )}
      {status.undo.isError && (
        <Alert variant="destructive" className="rounded-none border-x-0 border-t-0">
          <AlertDescription>{status.undo.error.message}</AlertDescription>
        </Alert>
      )}

      {/* On a sheet one surface scrolls; beside the page the timeline does. */}
      <div ref={scrollRef} className={sheet ? "min-h-0 flex-1 overflow-auto" : "contents"} data-testid="thread-scroll">
        <ThreadSubject thread={thread} />

        {/* On a sheet the comments come first: what may be done with the
            thread follows the conversation rather than pushing it down. */}
        {!sheet && (
          <ThreadPanels thread={thread} events={events} loading={isLoading} canApply={canApply} isAuthor={isAuthor} readOnly={readOnly} />
        )}

        <ThreadTimeline
          events={events}
          isLoading={isLoading}
          {...timelineRights(readOnly, { threadId, canRemoveAny: canModerate || isAdmin, undoableId: status.undoableId })}
          target={targetOfThread(thread)}
          onUndo={(eventId) => status.undo.mutate({ threadId, eventId })}
          undoing={status.undo.isPending}
          flow={Boolean(sheet)}
        />

        {sheet && (
          <ThreadPanels thread={thread} events={events} loading={isLoading} canApply={canApply} isAuthor={isAuthor} readOnly={readOnly} />
        )}
      </div>

      <Reply
        readOnly={readOnly}
        threadId={threadId}
        thread={thread}
        mayResolve={mayChangeStatus}
        collapsible={Boolean(sheet)}
        onOpen={() => scrollToEnd(scrollRef.current)}
      />
      <ShareToast toast={status.toast.toast} onDismiss={status.toast.dismiss} />
    </div>
  );
}
