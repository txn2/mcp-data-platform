import { BookOpen, CircleCheck, Flag, Globe, Link, Lock, Trash2 } from "lucide-react";
import { useState } from "react";
import { useUpdateThread } from "@/api/portal/hooks";
import type { Thread } from "@/api/portal/types";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { whyNot } from "@/lib/discussion";
import { useCopy } from "@/lib/useCopy";
import { ThreadStatusBadge } from "../ThreadBadges";
import { ThreadHead, type PanelFrame } from "../ThreadHead";
import { isClosed, KIND_LABEL } from "../meta";

interface HeaderProps extends PanelFrame {
  /** Not there until it has loaded. */
  thread?: Thread;
  /** Whether the reader may change who sees it and what it needs. */
  mayModerate: boolean;
  /** Left out where the reader may not delete it. */
  onDelete?: (() => void) | false;
  onBack?: () => void;
  /** Takes the place of the status for whoever may change it (#2532). */
  statusControl?: React.ReactNode;
  onLearn?: (() => void) | false;
  /** Asks whoever wrote it if it is fixed. */
  ask?: { name: string; onAsk: () => void } | false;
  /** How many messages a visitor would see. */
  messages?: number;
}

/** The first row of a thread: the way back, what it is, where it stands, and everything else behind More. */
export function ThreadHeader(props: HeaderProps) {
  const { thread, onBack, statusControl, sheet, onClose } = props;
  return (
    <ThreadHead title={thread ? KIND_LABEL[thread.kind] : "Feedback"} onBack={onBack} sheet={sheet} onClose={onClose}>
      {thread && (statusControl || <ThreadStatusBadge status={thread.status} className="pr-1" />)}
      {thread && offersMore(props) && <More {...props} thread={thread} />}
    </ThreadHead>
  );
}

/** Someone who only reads gets no menu. */
const offersMore = ({ mayModerate, onDelete, onLearn, ask }: HeaderProps) => mayModerate || Boolean(onDelete || onLearn || ask);

const linkTo = (thread: Thread) => `${window.location.origin}${window.location.pathname}#thread-${thread.id}`;

/** What can be done with a thread, in the order it is offered. */
function actionsOf({ thread, mayModerate, onLearn, ask }: HeaderProps & { thread: Thread }, change: (next: Changes) => void, external: boolean, onCopy: () => void, onShow: () => void): Action[] {
  const all: (Action | false | undefined)[] = [
    onLearn && { id: "learn", label: "Send to Knowledge", hint: "So agents can use what was learned", icon: BookOpen, onSelect: onLearn },
    ask && { id: "ask", label: "Ask if it is fixed", hint: `${ask.name} gets a message`, icon: CircleCheck, onSelect: ask.onAsk },
    { id: "copy", label: "Copy link", icon: Link, onSelect: onCopy },
    // An external person is not offered who sees it (#2227).
    mayModerate && !external && visitors(thread, () => change({ visibility: "internal" }), onShow),
    mayModerate && !isClosed(thread.status) && mustClose(thread, change),
  ];
  return all.filter((a): a is Action => Boolean(a));
}

type Changes = Partial<Pick<Thread, "visibility" | "requires_resolution">>;

const visitors = (thread: Thread, onHide: () => void, onShow: () => void): Action =>
  thread.visibility === "shared"
    ? { id: "visitors", label: "Hide from visitors", hint: "Only people here with access will see it", icon: Lock, onSelect: onHide }
    : { id: "visitors", label: "Let visitors see it", hint: "Anyone with a link to this item", icon: Globe, onSelect: onShow };

const mustClose = ({ requires_resolution: must }: Thread, change: (next: Changes) => void): Action => ({
  id: "must",
  label: must ? "It does not have to be closed" : "It must be closed",
  hint: must ? "Takes it out of the owner’s Inbox" : "Keeps it in the owner’s Inbox until it is",
  icon: Flag,
  onSelect: () => change({ requires_resolution: !must }),
});

function More(props: HeaderProps & { thread: Thread }) {
  const { thread, onDelete, messages = 1 } = props;
  const update = useUpdateThread();
  const { external } = usePortalAccess();
  const link = useCopy();
  const [showing, setShowing] = useState(false);
  const change = (next: Changes, onSuccess?: () => void) => update.mutate({ id: thread.id, ...next }, { onSuccess });
  const actions = actionsOf(props, change, external, () => link.copy(linkTo(thread)), () => setShowing(true));
  return (
    <>
      <span role="status" className="text-xs whitespace-nowrap text-muted-foreground empty:hidden">{said(link.copied, update.isError)}</span>
      <ActionMenu label="More for this thread" groups={[actions]} destructive={onDelete ? [{ id: "delete", label: "Delete", icon: Trash2, onSelect: onDelete }] : undefined} />
      {showing && (
        <LetVisitorsSee
          messages={messages}
          busy={update.isPending}
          failure={update.isError && `It was not changed: ${whyNot(update.error)}`}
          onClose={() => setShowing(false)}
          onYes={() => change({ visibility: "shared" }, () => setShowing(false))}
        />
      )}
    </>
  );
}

/** Asked first, since visitors read everything said so far, and who said it. */
function LetVisitorsSee({ messages, busy, failure, onClose, onYes }: { messages: number; busy: boolean; failure: React.ReactNode; onClose: () => void; onYes: () => void }) {
  return (
    <Sheet
      open
      kind="small"
      title="Let visitors see this conversation?"
      dirty={false}
      busy={busy}
      onClose={onClose}
      failure={failure}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
          <Button type="button" busy={busy && "Saving…"} onClick={onYes}>Let visitors see it</Button>
        </>
      }
    >
      <p>Anyone with a link to this item can read {messages > 1 ? `all ${messages} messages` : "it"}, with the names of the people who wrote them.</p>
    </Sheet>
  );
}

function said(copied: string, failed: boolean): string {
  if (failed) return "Not changed";
  if (copied === "yes") return "Link copied";
  return copied === "no" ? "Not copied" : "";
}
