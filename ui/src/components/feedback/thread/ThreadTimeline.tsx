import { useState } from "react";
import type { FeedbackTarget, ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { useDeleteThreadEvent, useDirectoryNames, useEditThreadEvent } from "@/api/portal/hooks";
import { Pencil, Trash2 } from "lucide-react";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { PersonPicture, When } from "@/components/ui/values";
import { useAuthStore } from "@/stores/auth";
import { whyNot } from "@/lib/discussion";
import { plural } from "@/lib/values";
import { CommentBody } from "../CommentBody";
import { useDraft, useLeave } from "../draftGuard";
import { MentionTextarea } from "../MentionTextarea";
import { STATUS_LABEL } from "../meta";
import { Stars } from "../Stars";
import { isStatusEvent } from "./StatusMenu";

/** Up to here a conversation is shown whole. Beyond it, the first message and the last ones. */
const WHOLE = 12;
const LAST = 10;

/** What became of the thread in Knowledge is said once, under the conversation. */
const SAID_ELSEWHERE = new Set(["insight_linked", "changeset_linked"]);

const DEEDS: Record<string, string> = { approval: "approved this", rejection: "declined this", rating: "rated this", validation_request: "asked if this is fixed" };

function statusDeed(e: ThreadEvent): string {
  const next = e.metadata?.["new_status"] as ThreadStatus | undefined;
  if (next === "resolved" || (!next && e.event_type === "resolution")) return "resolved this";
  return next ? `set this to ${STATUS_LABEL[next] ?? next}` : "changed the status";
}

/** What a person did, where it is not a message. */
function deed(e: ThreadEvent): string {
  if (isStatusEvent(e)) return statusDeed(e);
  if (e.event_type === "visibility_change") return e.metadata?.["to"] === "shared" ? "let visitors see this" : "hid this from visitors";
  return DEEDS[e.event_type] ?? "changed this";
}

/** The people the server told about a message. Any other name in it is text. */
function told(e: ThreadEvent): string[] {
  const raw = e.metadata?.["mentions"];
  return Array.isArray(raw) ? raw.filter((m): m is string => typeof m === "string") : [];
}

const SAYS = new Set(["comment", "approval", "rejection", "rating"]);
/** A message has a card. A decision without words is a line between them. */
const isMessage = (e: ThreadEvent) => e.event_type === "comment" || (SAYS.has(e.event_type) && Boolean(e.body?.trim())) || e.event_type === "rating";

interface TimelineProps {
  events: ThreadEvent[] | undefined;
  isLoading: boolean;
  /** Left out where the thread is only read. */
  threadId?: string;
  target?: FeedbackTarget;
  /** Whether the reader may delete what others wrote. */
  canRemoveAny?: boolean;
  /** The status change the reader can still take back. */
  undoableId?: string | null;
  onUndo?: (eventId: string) => void;
  undoing?: boolean;
}

/**
 * ThreadTimeline is what was said and decided, in order (#2532). Only a comment
 * can be changed, by whoever wrote it (#2514). The server decides all of it;
 * this only decides what is offered.
 */
export function ThreadTimeline({ events, isLoading, ...rest }: TimelineProps) {
  const [all, setAll] = useState(false);
  const mine = (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();
  const shown = (events ?? []).filter((e) => !SAID_ELSEWHERE.has(e.event_type));
  const names = useDirectoryNames(shown.map((e) => e.author_email).filter(Boolean));
  const fold = !all && shown.length > WHOLE;
  const hidden = shown.length - 1 - LAST;

  const row = (e: ThreadEvent) => {
    const email = e.author_email.toLowerCase();
    return <Entry key={e.id} event={e} own={mine !== "" && email === mine} known={names[email]} {...rest} />;
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5" data-testid="thread-timeline">
      {isLoading && <Loading />}
      {fold ? (
        <>
          {row(shown[0]!)}
          <Button type="button" variant="ghost" className="w-fit text-link" onClick={() => setAll(true)}>Show {plural(hidden, "earlier reply", "earlier replies")}</Button>
          {shown.slice(-LAST).map(row)}
        </>
      ) : shown.map(row)}
    </div>
  );
}

interface EntryProps extends Omit<TimelineProps, "events" | "isLoading"> {
  event: ThreadEvent;
  own: boolean;
  /** Their name, where the directory has one. */
  known?: string;
}

const canChange = (e: ThreadEvent) => e.event_type === "comment" && !e.deleted_at;

/** One thing that happened: a message, an answer or a decision. */
function Entry({ event: e, own, known, undoableId, onUndo, undoing, threadId, target, canRemoveAny }: EntryProps) {
  const name = own ? "You" : known || e.author_email;
  if (e.event_type === "validation_result") return <Answer event={e} name={name} />;
  if (!isMessage(e)) return <Line event={e} name={name} onUndo={undoableId === e.id ? onUndo : undefined} undoing={undoing} />;
  const mayChange = threadId !== undefined && canChange(e);
  return <Message event={e} name={name} known={known} threadId={threadId} target={target} own={own} canEdit={mayChange && own} canDelete={mayChange && Boolean(own || canRemoveAny)} />;
}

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
  if (e.metadata?.["result"] === "disputed") return <Note tone="warn" title={`${name} ${name === "You" ? "say" : "says"} this is still wrong.`}>{e.body && <>“{e.body}”</>}</Note>;
  return <Note>{name} confirmed that this is fixed.</Note>;
}

const NOT_SAVED = { title: "Throw away your changes?", text: "The message stays as it was." };

interface MessageProps {
  event: ThreadEvent;
  name: string;
  /** The name their picture is drawn from. */
  known?: string;
  threadId?: string;
  target?: FeedbackTarget;
  own: boolean;
  canEdit: boolean;
  canDelete: boolean;
}

function Message(props: MessageProps) {
  const { event: e, name, known, threadId, target, own } = props;
  const [doing, setDoing] = useState<"" | "editing" | "deleting">("");
  const done = () => setDoing("");
  return (
    <div className="flex gap-2.5" data-testid={`timeline-card-${e.id}`}>
      <span className="pt-0.5"><PersonPicture name={known} email={e.author_email || "?"} /></span>
      <div className="min-w-0 flex-1">
        <div className="flex min-h-6 items-start gap-1.5">
          <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1.5">
            <b className="min-w-0 truncate font-semibold" title={e.author_email}><bdi>{name}</bdi></b>
            <span className="text-xs text-muted-foreground"><When at={e.created_at} />{e.edited_at && !e.deleted_at && " · edited"}</span>
          </span>
          {doing !== "editing" && <MessageMenu {...props} onDo={setDoing} />}
        </div>
        {doing === "editing" && threadId && target ? <EditMessage threadId={threadId} event={e} target={target} onDone={done} /> : <Said event={e} />}
      </div>
      {doing === "deleting" && threadId && <DeleteMessage threadId={threadId} eventId={e.id} own={own} onClose={done} />}
    </div>
  );
}

function MessageMenu({ name, own, canEdit, canDelete, onDo }: MessageProps & { onDo: (what: "editing" | "deleting") => void }) {
  if (!canDelete) return null;
  return (
    <span className="-my-1.5">
      <ActionMenu
        label={own ? "More for your message" : `More for ${name}’s message`}
        groups={canEdit ? [[{ id: "edit", label: "Edit", icon: Pencil, onSelect: () => onDo("editing") }]] : []}
        destructive={[{ id: "delete", label: "Delete", icon: Trash2, onSelect: () => onDo("deleting") }]}
      />
    </span>
  );
}

/** The words of a message, or that they were deleted. */
function Said({ event: e }: { event: ThreadEvent }) {
  if (e.deleted_at) return <p className="text-muted-foreground italic">Message deleted</p>;
  return (
    <>
      {e.rating != null && <Stars value={e.rating} />}
      {e.body && <CommentBody body={e.body} mentions={told(e)} />}
    </>
  );
}

function EditMessage({ threadId, event, target, onDone }: { threadId: string; event: ThreadEvent; target: FeedbackTarget; onDone: () => void }) {
  const edit = useEditThreadEvent();
  const leave = useLeave();
  const [text, setText] = useState(event.body ?? "");
  useDraft(text !== (event.body ?? "") ? NOT_SAVED : null);
  const save = (ev: React.FormEvent) => {
    ev.preventDefault();
    if (text.trim() && !edit.isPending) edit.mutate({ threadId, eventId: event.id, body: text.trim() }, { onSuccess: onDone });
  };
  return (
    <form onSubmit={save} className="mt-1 grid grid-cols-[minmax(0,1fr)] gap-2">
      <MentionTextarea target={target} value={text} onChange={setText} rows={3} aria-label="Edit message" />
      {edit.isError && <p role="alert" className="text-destructive">It was not saved: {whyNot(edit.error)} The message stays as it was.</p>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!text.trim()} busy={edit.isPending && "Saving…"}>Save</Button>
        <Button type="button" variant="outline" disabled={edit.isPending} onClick={() => leave(onDone)}>Cancel</Button>
      </div>
    </form>
  );
}

function DeleteMessage({ threadId, eventId, own, onClose }: { threadId: string; eventId: string; own: boolean; onClose: () => void }) {
  const del = useDeleteThreadEvent();
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      destructive
      title={own ? "Delete your message?" : "Delete this message?"}
      description="It is deleted for everyone. This cannot be undone."
      confirmLabel="Delete message"
      loading={del.isPending}
      error={del.isError ? `It was not deleted: ${whyNot(del.error)}` : null}
      onConfirm={() => del.mutate({ threadId, eventId }, { onSuccess: onClose })}
    />
  );
}

/** How many messages a thread has, not counting deleted ones. */
export const countMessages = (events: ThreadEvent[] | undefined): number => (events ?? []).filter((e) => isMessage(e) && !e.deleted_at).length;
