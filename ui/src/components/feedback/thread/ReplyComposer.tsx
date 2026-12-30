import { useRef, useState, type Ref } from "react";
import { useAppendThreadEvent, useUpdateThread } from "@/api/portal/hooks";
import { overtakenBy } from "@/api/portal/hooks/conversations";
import type { Written } from "@/api/portal/hooks/itemTalk";
import { useName } from "@/api/portal/hooks/names";
import type { Thread, ThreadStatus } from "@/api/portal/types";
import { Composer, type ComposerHandle } from "@/components/discussion/Composer";
import { replyDraft } from "@/components/discussion/drafts";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { whyNot } from "@/lib/discussion";
import { sayWhen } from "@/lib/values";
import { isClosed } from "../meta";
import { targetOfThread } from "../targetFilter";

interface Props {
  ref?: Ref<ComposerHandle>;
  threadId: string;
  thread: Thread;
  /** The newest event that is shown. */
  after?: string;
  /** Whether the reader may change the status. */
  mayResolve: boolean;
  /** The people in the conversation, offered first after an @. */
  near?: string[];
  /** Runs once a reply is on the thread. */
  onPosted?: () => void;
  /** Runs when the reader starts to write, which makes the box higher. */
  onWrite?: () => void;
}

/** What replying does to a closed thread, which only someone who may change its status opens again. */
const closedNote = (mayResolve: boolean) => (mayResolve ? "This thread is closed. A reply reopens it." : "This thread is closed. Your reply does not reopen it.");

/**
 * ReplyComposer is the reply box at the foot of a thread (#2532): one line
 * until something is written, then with formatting and what sends it.
 */
export function ReplyComposer({ ref, threadId, thread, after, mayResolve, near, onPosted, onWrite }: Props) {
  const closed = isClosed(thread.status);
  const append = useAppendThreadEvent();
  const update = useUpdateThread();
  const [wanted, setWanted] = useState<ThreadStatus>("resolved");
  const box = useRef<HTMLDivElement>(null);
  const send = async (said: Written, status?: ThreadStatus) => {
    await append.mutateAsync({ threadId, event_type: "comment", format: "markdown", after, ...said });
    onPosted?.();
    // The buttons under the box are gone with its text.
    requestAnimationFrame(() => box.current?.querySelector("textarea")?.focus());
    if (!status) return;
    setWanted(status);
    update.mutate({ id: threadId, status });
  };
  return (
    <div
      ref={box}
      onFocus={(e) => { if (e.target instanceof HTMLTextAreaElement) onWrite?.(); }}
      className="grid flex-none grid-cols-[minmax(0,1fr)] gap-2 border-t px-3 py-2.5 md:px-4"
      data-testid="reply-composer"
    >
      {update.isError && <NotSet closed={closed} busy={update.isPending} onRetry={() => update.mutate({ id: threadId, status: wanted })} />}
      {closed && <p className="text-muted-foreground">{closedNote(mayResolve)}</p>}
      <Composer
        ref={ref}
        small
        target={targetOfThread(thread)}
        draft={replyDraft(threadId)}
        near={near}
        label="Reply"
        placeholder="Reply"
        send="Reply"
        onSend={(said) => send(said, closed && mayResolve ? "open" : undefined)}
        also={mayResolve && !closed ? { label: "Reply and resolve", onSend: (said) => send(said, "resolved") } : undefined}
        onStart={onWrite}
        sayWhy={(error) => <NotPosted error={error} />}
      />
    </div>
  );
}

/** Why a reply is not there: something failed, or somebody else wrote while it was being written. */
function NotPosted({ error }: { error: unknown }) {
  const first = overtakenBy(error);
  const by = useName(first?.by);
  if (first) return <>{by || first.by} wrote first, {sayWhen(new Date(first.at))}. Your reply has not been sent. Check the new reply above, then send yours.</>;
  return <>Your reply could not be posted: {whyNot(error)} Your text is kept.</>;
}

/** The reply is there, but the status it came with is not. */
function NotSet({ closed, busy, onRetry }: { closed: boolean; busy: boolean; onRetry: () => void }) {
  return (
    <Note tone="warn">
      {closed ? "Your reply was posted, but the thread is still closed. " : "Your reply was posted, but the thread could not be resolved. It is still open. "}
      <Button type="button" variant="link" disabled={busy} onClick={onRetry}>{closed ? "Reopen" : "Set to Resolved"}</Button>
    </Note>
  );
}
