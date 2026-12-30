import { useEffect, useRef, useState } from "react";
import { CircleCheck, Reply } from "lucide-react";

import type { ItemTalk } from "@/api/portal/hooks/itemTalk";
import type { FeedbackTarget } from "@/api/portal/types";
import type { WorkRefs } from "@/components/feedback/CommentBody";
import { Button } from "@/components/ui/button";
import { whyNot } from "@/lib/discussion";
import { readDraft } from "@/lib/drafts";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { CommentCard, nameIn, type CardProps } from "./CommentCard";
import { Composer, type ComposerHandle } from "./Composer";
import { replyDraft } from "./drafts";
import { inOneLine, type Strand } from "./strands";

/** What every comment of one discussion is given. */
export interface Shared {
  target: FeedbackTarget;
  names: Record<string, string>;
  refs?: WorkRefs;
  leads: boolean;
  /** Why nobody can write here now. */
  locked: boolean;
  near: string[];
  talk: Pick<ItemTalk, "answer" | "settle" | "open">;
  linkOf: (event: string) => string;
  onMakeItem?: (text: string) => void;
}

/** Up to here replies are shown whole. Beyond it, the last two. */
const WHOLE = 3;
const LAST = 2;

/** Answering a comment: whether the box is there, and what is quoted into it. */
function useReply(thread: string, locked: boolean) {
  const [writing, setWriting] = useState(() => !locked && readDraft(replyDraft(thread)) !== null);
  const [quote, setQuote] = useState<{ text: string } | null>(null);
  return {
    writing: writing && !locked,
    quote,
    start: (text?: string) => {
      setWriting(true);
      setQuote(text === undefined ? null : { text });
    },
    done: () => {
      setWriting(false);
      setQuote(null);
    },
  };
}

/** One comment, the replies under it, and answering it. A resolved one is a line until it is opened. */
export function StrandCard({ strand: s, open: sought, ...all }: Shared & { strand: Strand; /** A link leads to something in it, so it is shown whole. */ open: boolean }) {
  const [whole, setWhole] = useState(sought);
  useEffect(() => {
    if (sought) setWhole(true);
  }, [sought]);
  const reply = useReply(s.id, all.locked);
  const start = (text?: string) => {
    reply.start(text);
    setWhole(true);
  };
  if (s.settled && !whole && !reply.writing) return <Settled strand={s} names={all.names} onShow={() => setWhole(true)} />;
  const card = { ...all, thread: s.id, onQuote: start };
  return (
    <article aria-label={`Comment by ${nameIn(all.names, s.root.author_email)}`} className="grid grid-cols-[minmax(0,1fr)] rounded-lg border bg-card" data-thread={s.id}>
      {s.settled && <SettledHead {...all} strand={s} onHide={() => setWhole(false)} />}
      <div className="px-3 py-2.5">
        <CommentCard {...card} event={s.root} link={all.linkOf(s.root.id)} answers={s.replies.filter((r) => !r.deleted_at).length}>
          <Acts {...all} strand={s} onReply={() => start()} />
        </CommentCard>
      </div>
      {(s.replies.length > 0 || reply.writing) && (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5 border-t bg-background/50 py-2.5 pr-3 pl-6 md:pl-12">
          <Replies card={card} strand={s} whole={whole} onWhole={setWhole} />
          {reply.writing && <Answer {...all} strand={s} quote={reply.quote} onDone={reply.done} />}
        </div>
      )}
    </article>
  );
}

/** Answering and resolving, beside the reactions. */
function Acts({ strand: s, locked, talk, onReply }: Shared & { strand: Strand; onReply: () => void }) {
  if (locked) return null;
  return (
    <>
      <Button type="button" variant="ghost" size="xs" onClick={onReply}><Reply aria-hidden />Reply</Button>
      {!s.settled && <Settle strand={s} talk={talk} />}
    </>
  );
}

function SettledHead({ strand: s, names, locked, talk, onHide }: Shared & { strand: Strand; onHide: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 border-b px-3 py-1">
      <CircleCheck aria-hidden className="size-4 text-ok" />
      <span className="min-w-0 flex-1 text-muted-foreground">Resolved by {nameIn(names, s.settled!.by)}</span>
      {!locked && <Settle strand={s} talk={talk} />}
      <Button type="button" variant="ghost" size="sm" onClick={onHide}>Hide</Button>
    </div>
  );
}

/** The replies in the order they were written. Of many, the last two until the others are asked for. */
function Replies({ card, strand: { replies }, whole, onWhole }: { card: Shared & Pick<CardProps, "thread" | "onQuote">; strand: Strand; whole: boolean; onWhole: (whole: boolean) => void }) {
  const folds = replies.length > WHOLE;
  return (
    <>
      {folds && <Fold more={replies.length - LAST} whole={whole} onWhole={onWhole} />}
      {(folds && !whole ? replies.slice(-LAST) : replies).map((r) => <CommentCard key={r.id} {...card} event={r} link={card.linkOf(r.id)} />)}
    </>
  );
}

function Fold({ more, whole, onWhole }: { more: number; whole: boolean; onWhole: (whole: boolean) => void }) {
  return <Button type="button" variant="link" size="sm" className="w-fit px-0" onClick={() => onWhole(!whole)}>{whole ? "Show only the last two" : `Show ${plural(more, "earlier reply", "earlier replies")}`}</Button>;
}

function Settled({ strand: { root, replies, settled }, names, onShow }: { strand: Strand; names: Record<string, string>; onShow: () => void }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border bg-card px-3 py-1 text-muted-foreground">
      <CircleCheck aria-hidden className="size-4 shrink-0 text-ok" />
      <span className="min-w-0 flex-1 truncate"><b className="font-medium text-foreground"><bdi>{nameIn(names, root.author_email)}</bdi></b>: {root.deleted_at ? "This comment was deleted." : inOneLine(root.body ?? "") || "A file"}</span>
      <span className="shrink-0 text-xs max-md:hidden">Resolved by {nameIn(names, settled!.by)}{replies.length > 0 && `, ${plural(replies.length, "reply", "replies")}`}</span>
      <Button type="button" variant="ghost" size="sm" onClick={onShow}>Show</Button>
    </div>
  );
}

/** Resolves a comment, or opens it again. */
function Settle({ strand: s, talk }: { strand: Strand; talk: Shared["talk"] }) {
  const [busy, setBusy] = useState(false);
  const done = Boolean(s.settled);
  const run = (go: () => Promise<void>, said?: () => void) => {
    setBusy(true);
    go().then(said, (e: unknown) => toast({ text: `It was not changed: ${whyNot(e)}` })).finally(() => setBusy(false));
  };
  const undo = () => talk.open(s.id).catch((e: unknown) => toast({ text: `It was not opened again: ${whyNot(e)}` }));
  if (done) return <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => run(() => talk.open(s.id))}>Open again</Button>;
  return <Button type="button" variant="ghost" size="xs" disabled={busy} onClick={() => run(() => talk.settle(s.id), () => toast({ text: "Resolved", undo: () => void undo() }))}><CircleCheck aria-hidden />Resolve</Button>;
}

function Answer({ strand: s, target, near, talk, quote, onDone }: Shared & { strand: Strand; quote: { text: string } | null; onDone: () => void }) {
  const box = useRef<ComposerHandle>(null);
  const put = useRef<object>(null);
  useEffect(() => {
    if (!quote || put.current === quote) return;
    put.current = quote;
    box.current?.quote(quote.text);
  }, [quote]);
  return (
    <Composer
        ref={box}
        focus
        target={target}
        draft={replyDraft(s.id)}
        near={near}
        rows={2}
        label="Write a reply"
        placeholder="Write a reply"
        send="Reply"
        onSend={(said) => talk.answer(s.id, said).then(onDone)}
        onCancel={onDone}
      />
  );
}
