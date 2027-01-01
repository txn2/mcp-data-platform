import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowDown, ArrowUp, ChevronDown, History as HistoryIcon } from "lucide-react";

import { useDiscussionPlace } from "@/api/portal/hooks/discussion";
import type { ItemTalk } from "@/api/portal/hooks/itemTalk";
import type { FeedbackTarget, ThreadEvent } from "@/api/portal/types";
import { useWorkRefs } from "@/components/feedback/MentionTextarea";
import { useRemembered } from "@/components/layout/nav/remembered";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Changes, History, type HistoryProps } from "@/components/ui/history";
import { Loading, Note, NotLoaded } from "@/components/ui/say";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SearchBox } from "@/components/ui/text-field";
import { actorName, type HistoryEntry } from "@/lib/discussion";
import { plural, sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { nameIn } from "./CommentCard";
import { Composer } from "./Composer";
import { newDraft } from "./drafts";
import { StrandCard, type Shared } from "./StrandCard";
import { countOf, listed, says, strandsOf, waitingOf, writersOf, type Listed, type Strand } from "./strands";

interface DiscussionProps {
  /** The page it is about: a work item, an epic or another page of a project. */
  page: string;
  talk: ItemTalk;
  names: Record<string, string>;
  /** What was changed, the newest first. */
  history: HistoryEntry[];
  kinds: HistoryProps["kinds"];
  onPutBack?: HistoryProps["onPutBack"];
  current?: HistoryProps["current"];
  /** Why nobody can write here now. */
  closed?: string;
  /** The address of the page, which a comment's own address starts with. */
  href: string;
  onMakeItem?: (text: string) => void;
}

const SHOWS = [{ id: "comments", label: "Comments" }, { id: "history", label: "History" }, { id: "all", label: "All" }] as const;
type Show = (typeof SHOWS)[number]["id"];

/** How many comments are drawn at once, so that a long discussion opens quickly. */
const AT_ONCE = 50;
/** Where looking for a comment helps more than it takes up. */
const SEARCHED = 10;

/** The comments that were there when the page opened. What others write after that waits until it is asked for, so that nothing moves while someone reads. */
export function useShown({ conversations, loading }: Pick<ItemTalk, "conversations" | "loading">) {
  const me = (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();
  const [shown, setShown] = useState<ReadonlySet<string> | null>(null);
  const everything = useCallback(() => new Set(conversations.flatMap((c) => c.events.map((e) => e.id))), [conversations]);
  useEffect(() => {
    if (!loading) setShown((was) => was ?? everything());
  }, [loading, everything]);
  const isShown = useCallback((e: ThreadEvent) => shown === null || shown.has(e.id) || e.author_email.toLowerCase() === me, [shown, me]);
  return { isShown, showAll: () => setShown(everything()) };
}

/** What the address names: `#comment-<id>` one comment, `#thread-<id>` the comment a notice is about. */
export function useSought(strands: Strand[]): Strand | undefined {
  const [hash, setHash] = useState(() => window.location.hash);
  useEffect(() => {
    const look = () => setHash(window.location.hash);
    window.addEventListener("hashchange", look);
    return () => window.removeEventListener("hashchange", look);
  }, []);
  const [, what, id] = /^#(comment|thread)-([A-Za-z0-9_-]+)$/.exec(hash) ?? [];
  const strand = id === undefined ? undefined : strands.find((s) => (what === "thread" ? s.id === id : [s.root, ...s.replies].some((e) => e.id === id)));
  const went = useRef("");
  useEffect(() => {
    if (!strand || went.current === hash) return;
    went.current = hash;
    const el = document.getElementById(`comment-${what === "thread" ? strand.root.id : id}`);
    el?.scrollIntoView({ block: "center" });
    el?.focus({ preventScroll: true });
  }, [strand, hash, what, id]);
  return strand;
}

/** Whether the oldest stand first, as the person chose it last. */
export const useOldest = () => useRemembered(`discussion-oldest:${useAuthStore((s) => s.user?.email) ?? ""}`, false);

/**
 * The discussion of a work item, an epic or a topic: comments with replies,
 * files and reactions, what was changed, and both together (#3595, #3596).
 */
export function Discussion(props: DiscussionProps) {
  const { page, talk } = props;
  const target = useMemo((): FeedbackTarget => ({ type: "knowledge_page", id: page }), [page]);
  const [show, setShow] = useState<Show>("comments");
  const [oldest, setOldest] = useOldest();
  const { isShown, showAll } = useShown(talk);
  const strands = useMemo(() => strandsOf(talk.conversations, isShown), [talk.conversations, isShown]);
  const shared = useShared(props, target, strands);
  const heading = useRef<HTMLHeadingElement>(null);

  const parts = [
    <Write key="write" {...props} shared={shared} onSent={() => show === "history" && setShow("comments")} />,
    <Arrived
      key="arrived"
      count={show === "history" ? 0 : waitingOf(talk.conversations, isShown).length}
      oldest={oldest}
      onShow={() => {
        showAll();
        heading.current?.focus({ preventScroll: true });
      }}
    />,
    show === "history"
      ? <History key="list" bare title="History" oldest={oldest} entries={props.history} kinds={props.kinds} none="No changes yet." onPutBack={props.onPutBack} current={props.current} />
      : <Comments key="list" {...props} shared={shared} strands={strands} history={show === "all" ? props.history : NO_CHANGES} oldest={oldest} />,
  ];
  // The box and what is new stand next to the newest.
  if (oldest) parts.reverse();
  return (
    <section aria-label="Discussion" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 ref={heading} tabIndex={-1} className="font-semibold outline-none">Discussion <HowMany n={countOf(strands)} /></h3>
        <Tabs value={show} onValueChange={(v) => setShow(v as Show)}>
          <TabsList look="choice" aria-label="What to show">{SHOWS.map((s) => <TabsTrigger key={s.id} value={s.id}>{s.label}</TabsTrigger>)}</TabsList>
        </Tabs>
        <span className="ml-auto"><Order oldest={oldest} onOldest={setOldest} /></span>
      </div>
      {parts}
    </section>
  );
}

const HowMany = ({ n }: { n: number }) => (n > 0 ? <span className="font-normal text-muted-foreground tabular-nums">{n}</span> : null);

/** The box for a new comment, or why there is none. */
function Write({ page, talk, closed, shared, onSent }: DiscussionProps & { shared: Shared; onSent: () => void }) {
  if (closed) return <Note>{closed}</Note>;
  return (
    <Composer
      target={shared.target}
      draft={newDraft(page)}
      near={shared.near}
      label="Write a comment"
      placeholder="Write a comment. @ names someone, # a work item."
      send="Comment"
      onSend={(said) => talk.start(said).then(onSent)}
    />
  );
}

/** What others wrote while the page was read. It waits, so that nothing moves. */
export function Arrived({ count, oldest, onShow }: { count: number; oldest: boolean; onShow: () => void }) {
  const Way = oldest ? ArrowDown : ArrowUp;
  return <div role="status" className="grid empty:hidden">{count > 0 && <Button type="button" className="mx-auto w-fit" onClick={onShow}><Way aria-hidden />{plural(count, "new comment")}</Button>}</div>;
}

/** The comments, and the changes between them where they are asked for. A long discussion can be searched. */
function Comments(props: DiscussionProps & { shared: Shared; strands: Strand[]; oldest: boolean }) {
  const { talk, strands } = props;
  const [words, setWords] = useState("");
  if (talk.loading) return <Loading />;
  if (talk.failed) return <NotLoaded small what="The discussion" still="The rest of the page is not affected." onRetry={talk.again} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {strands.length > SEARCHED && <SearchBox label="Search comments" className="md:max-w-80" value={words} onChange={setWords} />}
      <List {...props} words={words.trim()} />
    </div>
  );
}

const NO_CHANGES: HistoryEntry[] = [];

function useShared({ names, closed, talk, href, onMakeItem }: DiscussionProps, target: FeedbackTarget, strands: Strand[]): Shared {
  const place = useDiscussionPlace(target);
  const refs = useWorkRefs(target);
  return { target, names, refs, leads: place?.leads ?? false, locked: Boolean(closed), near: writersOf(strands), talk, linkOf: (event) => `${href}#comment-${event}`, onMakeItem };
}

export function Order({ oldest, onOldest }: { oldest: boolean; onOldest: (oldest: boolean) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button type="button" variant="ghost">{oldest ? "Oldest first" : "Newest first"}<ChevronDown aria-hidden /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup value={oldest ? "oldest" : "newest"} onValueChange={(v) => onOldest(v === "oldest")}>
          <DropdownMenuRadioItem value="newest">Newest first</DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="oldest">Oldest first</DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const NOBODY = "Nobody has written anything yet. Ask a question, or say what you found.";

function List({ shared, strands, history, words, oldest, onPutBack, current }: DiscussionProps & { shared: Shared; strands: Strand[]; words: string; oldest: boolean }) {
  const [most, setMost] = useState(AT_ONCE);
  const sought = useSought(strands)?.id;
  const all = useMemo(() => {
    if (!words) return listed(strands, history, oldest);
    return listed(strands.filter((s) => says(s, words, (e) => nameIn(shared.names, e))), NO_CHANGES, oldest);
  }, [strands, history, words, oldest, shared.names]);
  // What a link leads to is drawn, however far down it is.
  const upTo = Math.max(most, all.findIndex((l) => l.id === sought) + 1);
  const left = all.length - upTo;
  if (all.length === 0) return <p className="px-0.5 py-2 text-muted-foreground">{words ? "No comments match." : NOBODY}</p>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {all.slice(0, upTo).map((l) => (l.kind === "strand"
        ? <StrandCard key={l.id} {...shared} strand={l.strand} open={l.id === sought} />
        : <Changed key={l.id} entries={l.entries} all={history} onPutBack={onPutBack} current={current} />))}
      {left > 0 && <Button type="button" variant="outline" className="mx-auto w-fit" onClick={() => setMost(upTo + AT_ONCE)}>Show {sayCount(Math.min(AT_ONCE, left))} more</Button>}
    </div>
  );
}

type Changing = Extract<Listed, { kind: "changes" }>["entries"];
const FEW = 2;

/** Changes in a row. More than two are one line until it is opened. */
function Changed({ entries, all, onPutBack, current }: { entries: Changing; all: HistoryEntry[]; onPutBack?: HistoryProps["onPutBack"]; current?: HistoryProps["current"] }) {
  const [open, setOpen] = useState(false);
  const folds = entries.length > FEW;
  const people = [...new Set(entries.map((e) => actorName(e.who)))];
  const by = people.length > FEW + 1 ? `${plural(people.length, "person", "people")}` : people.join(" and ");
  return (
    <div className="px-3">
      {folds && (
        <div className="flex items-center gap-2 text-muted-foreground">
          <HistoryIcon aria-hidden className="size-4 shrink-0" />
          <span className="min-w-0 flex-1 wrap-anywhere">{plural(entries.length, "change")} by {by}</span>
          <Button type="button" variant="ghost" size="sm" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide" : "Show"}</Button>
        </div>
      )}
      {(open || !folds) && <Changes entries={entries} all={all} onPutBack={onPutBack} current={current} />}
    </div>
  );
}
