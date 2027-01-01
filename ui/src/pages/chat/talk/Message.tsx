import { memo, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Clock, MessageSquareText, SmilePlus, TriangleAlert } from "lucide-react";

import type { ChatFile } from "@/api/portal/chatTypes";
import type { ReactionKind } from "@/api/portal/types";
import { useChangeMessage, useChatReaction } from "@/api/portal/hooks/chatTalk";
import { FileCard } from "@/components/discussion/Files";
import { REACTIONS } from "@/components/discussion/reactions";
import { CommentBody, type WorkRefs } from "@/components/feedback/CommentBody";
import { Button, IconButton } from "@/components/ui/button";
import { PersonPicture } from "@/components/ui/values";
import { changeDraft } from "@/lib/chat/drafts";
import { outbox, type Unsent } from "@/lib/chat/outbox";
import { keyOf, type Shown } from "@/lib/chat/shown";
import { sayReplies, sayRowTime } from "@/lib/chat/words";
import { whyNot } from "@/lib/discussion";
import { readDraft } from "@/lib/drafts";
import { pageOf } from "@/lib/filePlace";
import { scanMentions } from "@/lib/mentions";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { sayHour, sayMomentInFull } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { ChatBox } from "../box/ChatBox";
import { nameOf, useChatPlace } from "../place";
import { MessageMenu } from "./MessageMenu";

export interface MessageProps {
  message: Shown;
  /** It has the name above it. Otherwise it goes on from the one before. */
  named: boolean;
  /** An address leads to it. */
  sought?: boolean;
  /** Its buttons are where Tab goes: one message of the chat at a time. */
  stop: boolean;
  /** It is in an open thread. */
  inThread?: boolean;
  /** Only to be read: what can be done with it is where it was written. */
  quiet?: boolean;
  onQuote?: (text: string) => void;
}

/** Whether a message is being changed: asked for in its menu or from the box, or begun before the page was left. */
function useChanging(m: Shown, quiet?: boolean) {
  const { chat, toChange } = useChatPlace();
  const may = m.mine && chat.can.write && !quiet && !m.unsent && !m.deleted;
  const [changing, setChanging] = useState(() => may && readDraft(changeDraft(m.id)) !== null);
  useEffect(() => {
    if (toChange?.id === m.id) setChanging(true);
  }, [toChange, m.id]);
  return [may && changing, setChanging] as const;
}

const ROW = "group/message relative grid scroll-my-4 grid-cols-[38px_minmax(0,1fr)] gap-x-0.5 px-3 py-0.5 outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring md:px-4";

/** One message: who, when and what, its files and reactions, its thread, and what can be done with it. */
export const Message = memo(function Message(props: MessageProps) {
  const { message: m, named, stop, quiet } = props;
  const { phone } = useChatPlace();
  const row = useRef<HTMLElement>(null);
  const [picking, setPicking] = useState(false);
  const [changing, setChanging] = useChanging(m, quiet);
  const back = () => requestAnimationFrame(() => row.current?.focus());
  const acting: Acting = {
    message: m, inThread: props.inThread, onQuote: props.onQuote, tabIndex: stop ? 0 : -1, picking,
    onPicking: (on) => { setPicking(on); if (!on) back(); },
    onChange: () => setChanging(true),
  };
  const actions = !isStill(m) && !changing && !quiet && <Actions {...acting} />;
  return (
    <article
      ref={row}
      id={quiet ? undefined : `message-${m.id}`}
      data-message={keyOf(m)}
      tabIndex={acting.tabIndex}
      aria-label={`${m.by.name}, ${sayHour(new Date(m.at))}`}
      className={lookOf(props)}
    >
      <Beside message={m} named={named} />
      <div className="min-w-0">
        {named && <ByLine message={m}>{phone && actions}</ByLine>}
        {changing ? <Changing message={m} onDone={() => { setChanging(false); back(); }} /> : <Says message={m} />}
        <ChatFiles files={m.files} />
        <Under {...acting} />
      </div>
      {!phone && actions}
    </article>
  );
});

const lookOf = ({ named, sought }: MessageProps) => cn(ROW, named && "pt-2.5", sought ? "bg-selected" : "hover:bg-accent/60");

/** Nothing can be done with it: the server does not have it yet, or it is deleted. */
const isStill = (m: Shown) => Boolean(m.unsent ?? m.deleted);

/** The picture of who wrote it. Under the same name it is the time, for who points at the message. */
function Beside({ message: m, named }: Pick<MessageProps, "message" | "named">) {
  if (named) return <PersonPicture name={m.by.name} email={m.by.email} size="large" className="mt-0.5" />;
  return <span aria-hidden className="invisible pt-0.5 text-[length:10.5px] whitespace-nowrap text-muted-foreground tabular-nums group-hover/message:visible">{sayHour(new Date(m.at)).replace(/ [AP]M$/, "")}</span>;
}

/** Who wrote it, and when. */
function ByLine({ message: m, children }: { message: Shown; children?: ReactNode }) {
  const at = new Date(m.at);
  return (
    <div className="flex min-h-5.5 items-start gap-2">
      <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
        <b className="min-w-0 font-semibold wrap-anywhere" title={m.by.email}><bdi>{m.by.name}</bdi></b>
        <time dateTime={m.at} title={sayMomentInFull(at)} className="text-xs text-muted-foreground">{sayHour(at)}</time>
        {m.sent_with && <span className="text-xs text-muted-foreground">sent with {m.sent_with}</span>}
      </span>
      {children && <span className="-my-2.5 -mr-2">{children}</span>}
    </div>
  );
}

function Says({ message: m }: { message: Shown }) {
  const { refs } = useChatPlace();
  if (m.deleted) return <p className="text-muted-foreground italic">This message was deleted.</p>;
  return (
    <>
      {m.text && <Text text={m.text} refs={refs} />}
      {m.edited_at && <span className="text-xs text-muted-foreground" title={sayMomentInFull(new Date(m.edited_at))}>edited</span>}
    </>
  );
}

/** Drawn again only when it is another text: reading Markdown is most of the work of a long chat. */
const Text = memo(function Text({ text, refs }: { text: string; refs?: WorkRefs }) {
  const named = useMemo(() => scanMentions(text).map((n) => n.email), [text]);
  return <CommentBody body={text} mentions={named} refs={refs} className="[&>:first-child]:mt-0 [&>:last-child]:mb-0.5" />;
});

function Changing({ message: m, onDone }: { message: Shown; onDone: () => void }) {
  const change = useChangeMessage();
  return <div className="py-1"><ChatBox draft={changeDraft(m.id)} start={m.text} label="Change the message" send="Save" changing focus onSend={({ text }) => change.mutateAsync({ message: m, text }).then(onDone)} onCancel={onDone} /></div>;
}

/** The files of a message. One of a project is in its Resources and opens there. */
export function ChatFiles({ files, pictures = true }: { files: ChatFile[]; /** A picture shows. */ pictures?: boolean }) {
  const { onSave } = useChatPlace();
  // A key goes in a header, which a link does not send.
  const byKey = useAuthStore((s) => s.authMethod) === "apikey";
  if (files.length === 0) return null;
  return (
    <ul aria-label="Files" className="my-1 flex flex-wrap items-start gap-2">
      {files.map((f) => (
        <li key={f.id} className="max-w-full min-w-0">
          <FileCard name={f.name} size={f.size} drawn={pictures && f.picture ? f.href : undefined} href={f.href && f.resource ? pageOf({ resource_id: f.resource }) : f.href} onSave={f.resource || !f.href || (f.picture && !byKey) ? undefined : () => onSave(f)} />
        </li>
      ))}
    </ul>
  );
}

/** A message that the server does not have yet, and what can be done about it. */
function OnItsWay({ unsent: u }: { unsent: Unsent }) {
  if (u.state === "sending" && !u.waited) return <span className="sr-only" role="status">Sending</span>;
  const remove = <Button type="button" size="xs" variant="ghost" className="text-foreground" onClick={() => toast({ text: "Deleted", undo: outbox.drop(u.key) })}>Delete it</Button>;
  if (u.state !== "failed") {
    return (
      <div className="flex min-h-6 flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <p role="status" className="flex items-center gap-1.5"><Clock aria-hidden className="size-3.5" />Waiting to be sent</p>
        {/* The server may have it once it is on its way. */}
        {u.state === "waiting" && remove}
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-xs text-destructive">
      <p role="alert" className="flex items-center gap-1.5 wrap-anywhere"><TriangleAlert aria-hidden className="size-3.5 shrink-0" />Not sent{u.why ? `: ${u.why}` : "."}</p>
      <Button type="button" size="xs" variant="outline" className="text-foreground" onClick={() => outbox.again(u.key)}>Send again</Button>
      {remove}
    </div>
  );
}

function useReacting(m: Shown) {
  const { me, names } = useChatPlace();
  const react = useChatReaction();
  const given = REACTIONS.flatMap((r) => {
    const by = m.reactions.find((g) => g.reaction === r.id)?.by ?? [];
    return by.length > 0 ? [{ ...r, count: by.length, mine: by.some((b) => b.toLowerCase() === me.email.toLowerCase()), who: by.map((b) => nameOf(names, b)).join(", ") }] : [];
  });
  const put = (reaction: ReactionKind, on = !given.find((g) => g.id === reaction)?.mine) =>
    react.mutate({ message: m, reaction, on }, { onError: (e) => toast({ text: `Your reaction was not saved: ${whyNot(e)}` }) });
  return { given, put, busy: react.isPending };
}

/** What stands under a message: how it is sent, or its reactions and its thread. */
function Under(acting: Acting) {
  const { unsent } = acting.message;
  return unsent ? <OnItsWay unsent={unsent} /> : <Answers {...acting} />;
}

function Answers({ message: m, inThread, tabIndex, picking, onPicking }: Acting) {
  const { chat, phone } = useChatPlace();
  const { given, put, busy } = useReacting(m);
  return (
    <div className="mt-1 flex flex-wrap items-center gap-1.5 empty:hidden">
      {given.map((r) => (
        <Button key={r.id} type="button" size="xs" variant="outline" tabIndex={tabIndex} className="rounded-full aria-pressed:border-primary aria-pressed:bg-selected" aria-pressed={r.mine} aria-label={`${r.name}, ${r.count}`} title={r.who} disabled={!chat.can.write || busy} onClick={() => put(r.id, !r.mine)}>
          <span aria-hidden className="text-sm">{r.sign}</span>{r.count}
        </Button>
      ))}
      {picking && phone && <Six onPick={(r) => { put(r); onPicking(false); }} onClose={() => onPicking(false)} />}
      {!inThread && m.thread && m.thread.count > 0 && <ThreadLink message={m} tabIndex={tabIndex} />}
    </div>
  );
}

function ThreadLink({ message: m, tabIndex }: { message: Shown; tabIndex: number }) {
  const { onThread, waiting } = useChatPlace();
  const { count, last_at, people } = m.thread!;
  const fresh = waiting.some((r) => r.thread === m.id);
  return (
    <Button type="button" variant="ghost" size="xs" tabIndex={tabIndex} data-thread={m.id} className="-ml-1 px-1 text-sm text-link" onClick={() => onThread(m.id)}>
      <span aria-hidden className="flex gap-1">{people.map((p) => <PersonPicture key={p.email} name={p.name} email={p.email} />)}</span>
      {sayReplies(count)}{fresh && <span className="text-xs">New</span>}<span className="text-xs font-normal text-muted-foreground">last {sayRowTime(new Date(last_at))}</span>
    </Button>
  );
}

/** The reactions there are, to choose one. */
function Six({ onPick, onClose }: { onPick: (r: ReactionKind) => void; onClose: () => void }) {
  return (
    <span role="group" aria-label="React" className="inline-flex flex-wrap rounded-full border bg-card" onKeyDown={(e) => { if (e.key === "Escape") { e.stopPropagation(); onClose(); } }}>
      {REACTIONS.map((r, i) => <IconButton key={r.id} label={`React with ${r.name.toLowerCase()}`} size="icon-sm" autoFocus={i === 0} onClick={() => onPick(r.id)}><span aria-hidden>{r.sign}</span></IconButton>)}
    </span>
  );
}

/** What a person does with a message. */
interface Acting {
  message: Shown;
  inThread?: boolean;
  tabIndex: number;
  picking: boolean;
  onPicking: (on: boolean) => void;
  onQuote?: (text: string) => void;
  onChange: () => void;
}

/** What is offered for a message: beside a mouse once it is pointed at, on a phone only the menu. */
function Actions({ message: m, inThread, tabIndex, picking, onPicking, onQuote, onChange }: Acting) {
  const { chat, phone, onThread } = useChatPlace();
  const { put } = useReacting(m);
  const menu = <MessageMenu message={m} inThread={inThread} tabIndex={tabIndex} onReact={() => onPicking(true)} onQuote={onQuote} onChange={onChange} />;
  if (phone) return menu;
  return (
    <div className={cn("absolute -top-3 right-3.5 z-2 flex rounded-md border bg-card opacity-0 group-focus-within/message:opacity-100 group-hover/message:opacity-100 has-data-[state=open]:opacity-100", picking && "rounded-full border-0 opacity-100")}>
      {picking ? <Six onPick={(r) => { put(r); onPicking(false); }} onClose={() => onPicking(false)} /> : (
        <>
          {chat.can.write && <IconButton label="React" size="icon-sm" tabIndex={tabIndex} onClick={() => onPicking(true)}><SmilePlus aria-hidden /></IconButton>}
          {chat.can.write && !inThread && <IconButton label="Reply in a thread" size="icon-sm" tabIndex={tabIndex} onClick={() => onThread(m.id)}><MessageSquareText aria-hidden /></IconButton>}
          {menu}
        </>
      )}
    </div>
  );
}
