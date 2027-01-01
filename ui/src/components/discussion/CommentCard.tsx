import { useState } from "react";
import { Link, Pencil, Quote, SmilePlus, SquareCheck, Trash2 } from "lucide-react";

import { changedSince } from "@/api/changes";
import { useDeleteThreadEvent, useEditThreadEvent } from "@/api/portal/hooks";
import { useReact, useRevisions } from "@/api/portal/hooks/discussion";
import type { FeedbackTarget, ThreadEvent } from "@/api/portal/types";
import { CommentBody, type WorkRefs } from "@/components/feedback/CommentBody";
import { Stars } from "@/components/feedback/Stars";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { PersonPicture, When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { whyNot } from "@/lib/discussion";
import { readDraft } from "@/lib/drafts";
import { sayAddress } from "@/lib/person";
import { usePressedTasks } from "@/lib/tasks";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import { Changing, savedOf, told } from "./Changing";
import { editDraft } from "./drafts";
import { CommentFiles } from "./Files";
import { placedIn } from "./placed";
import { REACTIONS } from "./reactions";

export interface CardProps {
  event: ThreadEvent;
  thread: string;
  target: FeedbackTarget;
  /** The people in the discussion, by address. */
  names: Record<string, string>;
  refs?: WorkRefs;
  /** Nothing can be added or changed here now. It is still read. */
  locked?: boolean;
  /** The reader may delete what others wrote. */
  leads?: boolean;
  /** How many answers stay when it is deleted. */
  answers?: number;
  /** The address of this comment, where it has one. */
  link?: string;
  onQuote?: (text: string) => void;
  /** Starts a work item with these words. */
  onMakeItem?: (text: string) => void;
  /** The conversation went with its last message. */
  onGone?: () => void;
  /** Said beside the name: "Answer". */
  tag?: React.ReactNode;
  /** What else its menu offers. */
  also?: Action[];
  /** It is deleted only with the whole topic, whose first message it is. */
  first?: boolean;
  /** What else can be done with it, beside the reactions. */
  children?: React.ReactNode;
}

const useMyEmail = () => (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();
export const nameIn = (names: Record<string, string>, email: string) => names[email.toLowerCase()] || sayAddress(email) || "Unknown";

/**
 * One comment of any discussion of the portal: who, when and what, its files
 * and reactions, and what can be done with it (#3595, #3596). The server
 * decides all of it; this only decides what is offered.
 */
export function CommentCard({ event, ...given }: CardProps) {
  const tasks = useTasksOf(event, given.thread);
  if (event.deleted_at) return <Deleted event={event} />;
  return <Card {...given} event={{ ...event, body: event.body && tasks.text, version: tasks.version }} tasks={tasks} />;
}

function Card({ tasks, ...props }: CardProps & { tasks: ReturnType<typeof useTasksOf> }) {
  const { event: e, names, locked = false, tag, children } = props;
  const mine = useMyEmail() === e.author_email.toLowerCase() && e.author_email !== "";
  const [editing, setEditing] = useState(() => mine && !locked && readDraft(editDraft(e.id)) !== null);
  const name = nameIn(names, e.author_email);
  return (
    <div id={`comment-${e.id}`} tabIndex={-1} className="flex gap-2.5 rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring" data-testid={`timeline-card-${e.id}`}>
      <span className="pt-0.5"><PersonPicture name={names[e.author_email.toLowerCase()]} email={e.author_email || "?"} /></span>
      <div className="min-w-0 flex-1">
        <div className="flex min-h-6 items-start gap-1.5">
          <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1.5">
            <b className="min-w-0 truncate font-semibold" title={e.author_email && sayAddress(e.author_email)}><bdi>{name}</bdi></b>
            <When at={e.created_at} className="text-xs text-muted-foreground" />
            {e.edited_at && <Edited {...props} />}
            {tag}
          </span>
          {!editing && <More {...props} mine={mine} onEdit={() => setEditing(true)} />}
        </div>
        {editing && !tasks.saving
          ? <Changing {...props} onSaved={tasks.saved} onDone={() => setEditing(false)} />
          : <Says {...props} mine={mine} onTask={tasks.press} />}
        <CommentFiles files={e.files} placed={placedIn(e.body)} />
        {!editing && <div className="flex flex-wrap items-center gap-1 empty:hidden"><Reactions {...props} />{children}</div>}
      </div>
    </div>
  );
}

/** The text of a comment, and pressing its tasks, which changes the text. */
function useTasksOf(e: ThreadEvent, thread: string) {
  const edit = useEditThreadEvent();
  const save = (body: string, version?: string) => edit.mutateAsync({ threadId: thread, eventId: e.id, version, body }).then(savedOf);
  return usePressedTasks(savedOf(e), save, (error) =>
    toast({ text: changedSince(error) ? "The task was not changed: you changed this comment somewhere else. Try again." : `The task was not changed: ${whyNot(error)}` }));
}

const Says = ({ event: e, refs, locked, mine, onTask }: CardProps & { mine: boolean; onTask: (at: number, on: boolean) => void }) => (
  <>
    {e.rating != null && <Stars value={e.rating} />}
    {e.body && <CommentBody body={e.body} mentions={told(e)} plain={e.format === "plain"} refs={refs} onTask={mine && !locked ? onTask : undefined} />}
  </>
);

const Deleted = ({ event: e }: { event: ThreadEvent }) => (
  <p className="text-muted-foreground italic" data-testid={`timeline-card-${e.id}`}>This comment was deleted.{e.files_kept ? ` ${e.files_kept === 1 ? "Its file is" : "Its files are"} still in Resources.` : ""}</p>
);

const present = (all: (Action | false | undefined)[]) => all.filter((a): a is Action => Boolean(a));

type Offers = Pick<CardProps, "event" | "link" | "locked" | "leads" | "onQuote" | "onMakeItem"> & { mine: boolean };

/** What can be done with the words of a comment, without changing it. */
function usesOf({ event: { body: text = "" }, link, locked, onQuote, onMakeItem }: Offers): Action[] {
  const takes = text !== "";
  return present([
    link !== undefined && { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(link) },
    takes && !locked && onQuote && { id: "quote", label: "Quote", icon: Quote, onSelect: () => onQuote(text) },
    takes && onMakeItem && { id: "item", label: "Make a work item…", icon: SquareCheck, onSelect: () => onMakeItem(text) },
  ]);
}

function More({ onEdit, ...props }: CardProps & { mine: boolean; onEdit: () => void }) {
  const [deleting, setDeleting] = useState(false);
  const { event, locked, leads, mine, also = [], first } = props;
  const changes = !locked && event.event_type === "comment";
  return (
    <span className="-my-1.5">
      <ActionMenu
        label="More for this comment"
        groups={[also, usesOf(props), present([changes && mine && { id: "edit", label: "Change", icon: Pencil, onSelect: onEdit }])]}
        destructive={present([changes && !first && (mine || leads) && { id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setDeleting(true) }])}
      />
      {deleting && <DeleteSheet {...props} onClose={() => setDeleting(false)} />}
    </span>
  );
}

function DeleteSheet({ event: e, thread, answers = 0, onGone, onClose }: Pick<CardProps, "event" | "thread" | "answers" | "onGone"> & { onClose: () => void }) {
  const del = useDeleteThreadEvent(onGone ? "Conversation" : "Comment");
  const files = (e.files ?? []).filter((f) => f.unavailable !== "deleted").length;
  const remove = () => del.mutate({ threadId: thread, eventId: e.id }, { onSuccess: (res) => { onClose(); if (res.thread_deleted) onGone?.(); } });
  return (
    <Sheet
      open
      kind="small"
      title="Delete this comment?"
      dirty={false}
      busy={del.isPending}
      onClose={onClose}
      failure={del.isError && `The comment could not be deleted: ${whyNot(del.error)}`}
      footer={<><Button type="button" variant="outline" disabled={del.isPending} onClick={onClose}>Cancel</Button><Button type="button" variant="destructive" busy={del.isPending && "Deleting…"} onClick={remove}>Delete it</Button></>}
    >
      {answers > 0 && <p>Its {plural(answers, "reply stays", "replies stay").replace(/^1 /, "")}.</p>}
      {files > 0 && <p>{files === 1 ? "Its file stays" : "Its files stay"} in the project’s Resources.</p>}
      <p>People who were told about it may have read it.</p>
    </Sheet>
  );
}

/** That it was changed, and what it said before. */
function Edited(props: CardProps) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button type="button" variant="link" className="h-auto px-0 text-xs font-normal text-muted-foreground max-md:min-h-11" onClick={() => setOpen(true)}>edited</Button>
      {open && <Before {...props} onClose={() => setOpen(false)} />}
    </>
  );
}

function Before({ event: e, thread, refs, onClose }: CardProps & { onClose: () => void }) {
  const { data, isError, refetch } = useRevisions(thread, e.id);
  return (
    <Sheet open kind="small" title="Before it was changed" dirty={false} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
      {isError && <NotLoaded small what="The earlier text" onRetry={() => void refetch()} />}
      {!data && !isError && <Loading />}
      {data?.length === 0 && <p className="text-muted-foreground">What it said before was not kept.</p>}
      <ol className="grid grid-cols-[minmax(0,1fr)] gap-3">
        {data?.map((r, i) => (
          <li key={i} className="border-l-3 pl-2.5">
            <span className="text-xs text-muted-foreground">Until <When at={r.until} /></span>
            <CommentBody body={r.body} plain={e.format === "plain"} refs={refs} />
          </li>
        ))}
      </ol>
    </Sheet>
  );
}

const REACTION = "rounded-full aria-pressed:border-primary aria-pressed:bg-selected";

/** Who reacted, and reacting. */
function Reactions({ event: e, thread, names, locked }: CardProps) {
  const [picking, setPicking] = useState(false);
  const me = useMyEmail();
  const react = useReact();
  const given = REACTIONS.flatMap((r) => {
    const by = e.reactions?.find((g) => g.reaction === r.id)?.by ?? [];
    return by.length > 0 ? [{ ...r, by, mine: by.some((b) => b.toLowerCase() === me) }] : [];
  });
  if (e.event_type !== "comment") return null;
  const put = (reaction: (typeof REACTIONS)[number]["id"], on: boolean) => {
    setPicking(false);
    react.mutate({ thread, event: e.id, reaction, on }, { onError: (error) => toast({ text: `Your reaction was not saved: ${whyNot(error)}` }) });
  };
  return (
    <>
      {given.map((r) => (
        <Button key={r.id} type="button" size="xs" variant="outline" className={REACTION} aria-pressed={r.mine} aria-label={`${r.name}, ${r.by.length}`} title={r.by.map((b) => nameIn(names, b)).join(", ")} disabled={locked || react.isPending} onClick={() => put(r.id, !r.mine)}>
          <span aria-hidden>{r.sign}</span>{r.by.length}
        </Button>
      ))}
      {!locked && !picking && <IconButton label="React" size="icon-sm" onClick={() => setPicking(true)}><SmilePlus aria-hidden /></IconButton>}
      {picking && (
        <span role="group" aria-label="React" className={cn("inline-flex flex-wrap rounded-full border bg-card")} onKeyDown={(k) => { if (k.key === "Escape") { k.stopPropagation(); setPicking(false); } }}>
          {REACTIONS.map((r, i) => <IconButton key={r.id} label={`React with ${r.name.toLowerCase()}`} size="icon-sm" autoFocus={i === 0} onClick={() => put(r.id, !given.find((g) => g.id === r.id)?.mine)}><span aria-hidden>{r.sign}</span></IconButton>)}
        </span>
      )}
    </>
  );
}
