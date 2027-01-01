import { useMemo, useRef } from "react";
import { CircleCheck, SquareCheck } from "lucide-react";

import { useReplyTo, type SaidBy, type TopicPage } from "@/api/portal/hooks/projectTopics";
import type { FeedbackTarget, ThreadEvent } from "@/api/portal/types";
import { CommentCard, nameIn, type CardProps } from "@/components/discussion/CommentCard";
import { Composer, type ComposerHandle } from "@/components/discussion/Composer";
import { Arrived, Order, useOldest, useShown, useSought } from "@/components/discussion/Discussion";
import { replyDraft } from "@/components/discussion/drafts";
import { CommentFiles } from "@/components/discussion/Files";
import { placedIn } from "@/components/discussion/placed";
import { strandsOf, waitingOf, writersOf } from "@/components/discussion/strands";
import { CommentBody } from "@/components/feedback/CommentBody";
import { useWorkRefs } from "@/components/feedback/MentionTextarea";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import type { Navigate } from "../../words";
import { toTopic } from "../topicWords";
import { WorkLink } from "./TopicFacts";
import type { TopicActions } from "./useTopicActions";

interface TalkProps {
  project: string;
  topic: TopicPage;
  names: Record<string, string>;
  /** Makes work items here. */
  writes: boolean;
  acts: TopicActions;
  onNavigate: Navigate;
}

const CARD = "grid grid-cols-[minmax(0,1fr)] gap-1.5 rounded-lg border bg-card px-3 py-2.5";

/** What was said: the first message, the answer where there is one, and the replies. */
export function TopicTalk(props: TalkProps) {
  const { project, topic: t, names, writes, acts } = props;
  const target = useMemo((): FeedbackTarget => ({ type: "project", id: project }), [project]);
  const talk = useMemo(() => [{ id: t.id, kind: "comment" as const, status: "open" as const, events: t.events }], [t.id, t.events]);
  const { isShown, showAll } = useShown({ conversations: talk, loading: false });
  const strands = useMemo(() => strandsOf(talk, isShown), [talk, isShown]);
  const refs = useWorkRefs(target);
  const reply = useReplyTo(project, t.id);
  const [oldest, setOldest] = useOldest();
  const box = useRef<ComposerHandle>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  useSought(strands);
  const strand = strands[0];
  if (!strand) return null;

  const { root, replies } = strand;
  const answer = replies.find((e) => e.id === t.answer);
  const cardOf = (e: ThreadEvent): CardProps => ({
    event: e, thread: t.id, target, names, refs, locked: Boolean(t.closed), leads: t.can.pin,
    link: `${inBase(toTopic(project, t.id))}#comment-${e.id}`,
    onQuote: (text) => box.current?.quote(text),
    onMakeItem: writes ? (text) => acts.make({ event: e.id, text }) : undefined,
  });
  const parts = [
    t.closed
      ? <Closed key="write" closed={t.closed} names={names} onReopen={t.can.change ? acts.reopen : undefined} busy={acts.busy} />
      : <Composer key="write" ref={box} target={target} draft={replyDraft(t.id)} near={writersOf(strands)} label="Write a reply" placeholder="Write a reply. @ names someone, # a work item." send="Reply" onSend={(said) => reply.mutateAsync(said)} />,
    <Arrived key="arrived" count={waitingOf(talk, isShown).length} oldest={oldest} onShow={() => { showAll(); heading.current?.focus({ preventScroll: true }); }} />,
    <Replies key="list" {...props} replies={oldest ? replies : [...replies].reverse()} cardOf={cardOf} />,
  ];
  // The box and what is new stand next to the newest.
  if (oldest) parts.reverse();
  return (
    <>
      <article aria-label="First message" className={CARD}>
        <CommentCard {...cardOf(root)} first tag={t.started.assistant && <span className="text-xs text-muted-foreground">written with an assistant</span>} />
        <Made {...props} event={root.id} />
      </article>
      {answer && <Answer event={answer} names={names} refs={refs} href={cardOf(answer).link!} />}
      <section aria-label="Replies" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
        <div className="flex min-h-control items-center gap-2">
          <h3 ref={heading} tabIndex={-1} className="font-semibold outline-none">Replies {replies.length > 0 && <span className="font-normal text-muted-foreground tabular-nums">{sayCount(replies.length)}</span>}</h3>
          {replies.length > 1 && <span className="ml-auto"><Order oldest={oldest} onOldest={setOldest} /></span>}
        </div>
        {parts}
      </section>
    </>
  );
}

function Replies({ replies, cardOf, ...props }: TalkProps & { replies: ThreadEvent[]; cardOf: (e: ThreadEvent) => CardProps }) {
  const { topic: t, names, acts } = props;
  if (replies.length === 0) return <p className="px-0.5 py-2 text-muted-foreground">{t.closed ? "Nobody replied." : "Nobody has replied yet."}</p>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {replies.map((e) => (
        <article key={e.id} aria-label={`Reply by ${nameIn(names, e.author_email)}`} className={CARD}>
          <CommentCard {...cardOf(e)} also={acts.ofReply(e)} tag={e.id === t.answer && <Badge variant="success"><CircleCheck aria-hidden />Answer</Badge>} />
          <Made {...props} event={e.id} />
        </article>
      ))}
    </div>
  );
}

/** The reply that answers the topic, where nobody has to look for it. */
function Answer({ event: e, names, refs, href }: Pick<CardProps, "event" | "names" | "refs"> & { href: string }) {
  return (
    <section aria-label="Answer" className="grid grid-cols-[minmax(0,1fr)] gap-1.5 rounded-lg border border-l-3 border-l-ok bg-card px-3 py-2.5">
      <div className="flex flex-wrap items-center gap-x-1.5">
        <CircleCheck aria-hidden className="size-4 shrink-0 text-ok" />
        <h3 className="font-semibold">Answer by <bdi>{nameIn(names, e.author_email)}</bdi></h3>
        <When at={e.created_at} className="text-xs text-muted-foreground" />
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start pl-5.5">
        {e.body && <CommentBody body={e.body} refs={refs} />}
        <CommentFiles files={e.files} placed={placedIn(e.body)} />
        <Button asChild variant="link" size="sm" className="px-0"><a href={href}>Go to the reply</a></Button>
      </div>
    </section>
  );
}

/** The work items that were made from a message, under it. */
function Made({ project, topic, event, onNavigate }: TalkProps & { event: string }) {
  const work = topic.work.filter((w) => w.event === event);
  if (work.length === 0) return null;
  return (
    <div className="ml-7.5 grid gap-1 border-t pt-1.5">
      {work.map((w) => <span key={w.reference} className="flex min-w-0 flex-wrap items-center gap-x-1.5"><SquareCheck aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="text-muted-foreground">Work item made from this:</span><WorkLink project={project} work={w} onNavigate={onNavigate} /></span>)}
    </div>
  );
}

function Closed({ closed, names, busy, onReopen }: { closed: SaidBy; names: Record<string, string>; busy: boolean; onReopen?: () => void }) {
  return (
    <Note title="This topic is closed">
      <p>{nameIn(names, closed.email)} closed it <When at={closed.at} />.</p>
      <p>{onReopen ? "Reopen it to add a reply." : "It can be read, and gets no more replies."}</p>
      {onReopen && <div className="mt-1.5"><Button type="button" variant="outline" busy={busy && "Reopening…"} onClick={onReopen}>Reopen topic</Button></div>}
    </Note>
  );
}
