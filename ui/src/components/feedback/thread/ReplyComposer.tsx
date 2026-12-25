import { useEffect, useRef, useState } from "react";
import { useAppendThreadEvent, useUpdateThread } from "@/api/portal/hooks";
import { overtakenBy } from "@/api/portal/hooks/conversations";
import { useName } from "@/api/portal/hooks/names";
import type { Thread, ThreadStatus } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { whyNot } from "@/lib/discussion";
import { sayWhen } from "@/lib/values";
import { MentionTextarea } from "../MentionTextarea";
import { isClosed } from "../meta";
import { targetOfThread } from "../targetFilter";

const draftKey = (threadId: string) => `thread-reply-draft:${threadId}`;

function readDraft(threadId: string): string {
  try {
    return sessionStorage.getItem(draftKey(threadId)) ?? "";
  } catch {
    return "";
  }
}

function writeDraft(threadId: string, text: string) {
  try {
    if (text) sessionStorage.setItem(draftKey(threadId), text);
    else sessionStorage.removeItem(draftKey(threadId));
  } catch {
    // A browser with storage blocked keeps the draft only in the box.
  }
}

interface Props {
  threadId: string;
  thread: Thread;
  /** The newest event that is shown. */
  after?: string;
  /** Whether the reader may change the status. */
  mayResolve: boolean;
  /** Runs once a reply is on the thread. */
  onPosted?: () => void;
  /** Runs when the reader starts to write, which makes the box higher. */
  onWrite?: () => void;
}

/** What replying does to a closed thread, which only someone who may change its status opens again. */
const closedNote = (mayResolve: boolean) => (mayResolve ? "This is closed. A reply opens it again." : "This is closed. Your reply is added, and it stays closed.");

/**
 * ReplyComposer is the reply box at the foot of a thread (#2532): one line
 * until something is written, then with formatting and what sends it. What was
 * started is kept while the reader looks elsewhere.
 */
export function ReplyComposer({ threadId, thread, after, mayResolve, onPosted, onWrite }: Props) {
  const [reply, setReply] = useState(() => readDraft(threadId));
  useEffect(() => writeDraft(threadId, reply), [threadId, reply]);
  const closed = isClosed(thread.status);
  const { post, busy, append, update, retry } = usePost(threadId, after, () => {
    // What was typed while it was being sent stays.
    setReply((now) => (now.startsWith(reply) ? now.slice(reply.length).trimStart() : now));
    onPosted?.();
    // The buttons under the box are gone with its text.
    requestAnimationFrame(() => form.current?.querySelector("textarea")?.focus());
  });
  const form = useRef<HTMLFormElement>(null);
  const reopens = closed && mayResolve;
  const send = (status: ThreadStatus | undefined = reopens ? "open" : undefined) => post(reply.trim(), status);
  const started = reply.trim() !== "";
  const change = (text: string) => {
    if (!started && text.trim() !== "") onWrite?.();
    setReply(text);
  };
  return (
    <form
      ref={form}
      onFocus={(e) => { if (e.target instanceof HTMLTextAreaElement) onWrite?.(); }}
      onSubmit={(e) => {
        e.preventDefault();
        send();
      }}
      className="grid flex-none grid-cols-[minmax(0,1fr)] gap-2 border-t px-3 py-2.5 md:px-4"
      data-testid="reply-composer"
    >
      {append.isError && <NotPosted error={append.error} />}
      {update.isError && <NotSet closed={closed} busy={update.isPending} onRetry={retry} />}
      {closed && <p className="text-muted-foreground">{closedNote(mayResolve)}</p>}
      <MentionTextarea
        target={targetOfThread(thread)}
        value={reply}
        onChange={change}
        placeholder="Reply"
        aria-label="Reply"
        {...(started ? { rows: 3, tools: true } : { rows: 1, className: "min-h-control" })}
      />
      {started && <Send busy={busy} again={append.isError} onResolve={mayResolve && !closed ? () => send("resolved") : undefined} />}
    </form>
  );
}

/** Why a reply is not there: something failed, or somebody else wrote while it was being written. */
function NotPosted({ error }: { error: Error }) {
  const first = overtakenBy(error);
  const by = useName(first?.by);
  if (first) return <Note tone="warn" title={`${by || first.by} wrote first, ${sayWhen(new Date(first.at))}.`}>Your text is still here and was not sent. Read theirs above, then send yours if it still fits.</Note>;
  return <Note tone="error">It could not be posted: {whyNot(error)} Your text is still here.</Note>;
}

function Send({ busy, again, onResolve }: { busy: boolean; again: boolean; onResolve?: () => void }) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <span className="mr-auto text-xs text-muted-foreground max-md:hidden">{SEND_KEY} sends</span>
      {onResolve && <Button type="button" variant="outline" disabled={busy} onClick={onResolve}>Reply and resolve</Button>}
      <Button type="submit" busy={busy && "Posting…"}>{again ? "Try again" : "Reply"}</Button>
    </div>
  );
}

/** What sends a message, as it is written on the reader's keyboard. */
export const SEND_KEY = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ Enter" : "Ctrl Enter";

/** The reply is there, but the status it came with is not. */
function NotSet({ closed, busy, onRetry }: { closed: boolean; busy: boolean; onRetry: () => void }) {
  return (
    <Note tone="warn">
      {closed ? "Your reply was posted, but the thread is still closed. " : "Your reply was posted, but the thread could not be resolved. It is still open. "}
      <Button type="button" variant="link" disabled={busy} onClick={onRetry}>{closed ? "Open it again" : "Set to Resolved"}</Button>
    </Note>
  );
}

/** Posts the reply, and then sets the status that goes with it. */
function usePost(threadId: string, after: string | undefined, onPosted: () => void) {
  const append = useAppendThreadEvent();
  const update = useUpdateThread();
  const [wanted, setWanted] = useState<ThreadStatus>("resolved");
  const busy = append.isPending || update.isPending;
  const post = (body: string, status?: ThreadStatus) => {
    if (!body || busy) return;
    append.mutate({ threadId, event_type: "comment", body, after }, {
      onSuccess: () => {
        onPosted();
        if (!status) return;
        setWanted(status);
        update.mutate({ id: threadId, status });
      },
    });
  };
  return { append, update, busy, post, retry: () => update.mutate({ id: threadId, status: wanted }) };
}
