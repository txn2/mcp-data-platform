import { useEffect, useRef, useState } from "react";
import { MessageSquare, Plus, Search } from "lucide-react";
import { useDirectoryNames } from "@/api/portal/hooks";
import type { ThreadWithMeta } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { Input } from "@/components/ui/input";
import { Loading, Say } from "@/components/ui/say";
import { useAuthStore } from "@/stores/auth";
import { splitBody } from "@/lib/mentions";
import { plural } from "@/lib/values";
import { Quote } from "./Quote";
import { ThreadKindBadge, ThreadStatusBadge } from "./ThreadBadges";
import { formatRelative, isClosed, KIND_LABEL, needsClosing, threadHeading } from "./meta";

type Show = "open" | "closed" | "all";

/** What the reader is looking at, kept while they read a thread. */
export interface ListView {
  show: Show;
  find: string;
  /** Only threads about one passage: the ones it was pressed for. */
  only?: string[];
  count: number;
}

const STEP = 20;
export const FIRST_VIEW: ListView = { show: "open", find: "", count: STEP };
/** Beyond this many, words are quicker than scrolling. */
const FEW = 5;

interface Props {
  threads: ThreadWithMeta[];
  isLoading: boolean;
  onSelect: (threadId: string) => void;
  /** Leave it out where nothing can be added. */
  onAdd?: () => void;
  /** The reader looks after the item, rather than only reads it. */
  owner?: boolean;
  /** The server has older threads than these. */
  hasMore?: boolean;
  view?: ListView;
  onView?: (view: ListView) => void;
}

/** The first line of a message as words, without its formatting. */
export const plainWords = (text: string, names: Record<string, string>): string =>
  splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email] ?? s.email}` : s.text)).join("")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/(\*\*|__|`|^#+\s|^>\s?)/g, "").trim();

const fitsShow = (t: ThreadWithMeta, show: Show) => show === "all" || (show === "open") !== isClosed(t.status);

export function ThreadList({ threads, isLoading, onSelect, onAdd, owner = false, hasMore = false, view: given, onView }: Props) {
  const [own, setOwn] = useState(FIRST_VIEW);
  const view = given ?? own;
  const setView = (next: Partial<ListView>) => (onView ?? setOwn)({ ...view, ...next });
  const names = useDirectoryNames(threads.map((t) => t.author_email));
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  if (isLoading) return <div className="p-3 md:p-4"><Loading /></div>;
  if (threads.length === 0) return <Nothing owner={owner} onAdd={onAdd} />;

  const nameOf = (t: ThreadWithMeta) => (t.author_email.toLowerCase() === me ? "You" : names[t.author_email.toLowerCase()] || t.author_email);
  const words = view.find.trim().toLowerCase();
  const text = (t: ThreadWithMeta) => [KIND_LABEL[t.kind], plainWords(threadHeading(t), names), nameOf(t), t.author_email, t.anchor?.type === "text_quote" ? t.anchor.exact : ""].join(" ").toLowerCase();
  const found = threads.filter((t) => (view.only ? view.only.includes(t.id) : fitsShow(t, view.show)) && (!words || text(t).includes(words)));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5 px-3 py-3 md:px-4">
      {view.only
        ? <OnePassage threads={found} onAll={() => setView({ only: undefined })} />
        : <Tools threads={threads} view={view} hasMore={hasMore} onView={setView} />}
      <ul className="grid grid-cols-[minmax(0,1fr)] divide-y">
        {found.slice(0, view.count).map((t) => <Row key={t.id} thread={t} name={nameOf(t)} text={plainWords(threadHeading(t), names)} onSelect={() => onSelect(t.id)} />)}
      </ul>
      {found.length === 0 && <p role="status" className="py-4 text-center text-muted-foreground wrap-anywhere">{nothingHere(view)}</p>}
      {found.length > view.count && <Button type="button" variant="outline" onClick={() => setView({ count: view.count + STEP })}>{showMore(found.length - view.count)}</Button>}
    </div>
  );
}

const showMore = (left: number) => (left > STEP ? `Show ${STEP} more of ${left}` : `Show ${left} more`);

/** Open or closed, and words to look for. Counts only when every thread is here to be counted. */
function Tools({ threads, view, hasMore, onView }: { threads: ThreadWithMeta[]; view: ListView; hasMore: boolean; onView: (view: Partial<ListView>) => void }) {
  const open = threads.filter((t) => !isClosed(t.status)).length;
  const must = threads.filter(needsClosing).length;
  const count = (label: string, n: number) => (hasMore ? label : `${label} ${n}`);
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <SegmentField
          label="Show"
          className="[&>:first-child]:sr-only"
          value={view.show}
          onChange={(show) => onView({ show, count: STEP })}
          options={[{ value: "open", label: count("Open", open) }, { value: "closed", label: count("Closed", threads.length - open) }, { value: "all", label: "All" }]}
        />
        {must > 0 && !hasMore && <span className="text-xs text-muted-foreground">{must === 1 ? "1 needs" : `${must} need`} closing</span>}
      </div>
      {threads.length > FEW && (
        <div className="relative">
          <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input type="search" aria-label="Find in feedback" placeholder="Find by words or person" className="pl-8" value={view.find} onChange={(e) => onView({ find: e.target.value, count: STEP })} />
        </div>
      )}
    </>
  );
}

function OnePassage({ threads, onAll }: { threads: ThreadWithMeta[]; onAll: () => void }) {
  const quote = threads.map((t) => t.anchor).find((a) => a?.type === "text_quote");
  return (
    <div className="flex items-center gap-2">
      <span className="min-w-0 flex-1">{quote?.type === "text_quote" && <Quote text={quote.exact} />}</span>
      <Button type="button" variant="ghost" className="text-link" onClick={onAll}>Show all passages</Button>
    </div>
  );
}

function nothingHere({ find, show }: ListView): string {
  if (find.trim()) return `Nothing matches “${find.trim()}”.`;
  return show === "open" ? "All feedback is resolved." : "Nothing here yet.";
}

function Nothing({ owner, onAdd }: { owner: boolean; onAdd?: () => void }) {
  return (
    <div className="px-3 md:px-4">
      <Say icon={MessageSquare} small title="Nothing has been said yet" actions={onAdd && <Button type="button" onClick={onAdd}><Plus aria-hidden />Add feedback</Button>}>
        {owner
          ? "When someone asks a question or points out a mistake, it appears here and you are told. You can also leave a note yourself."
          : "Ask a question, point out a mistake or say it is good. The owner is told, and answers here."}
      </Say>
    </div>
  );
}

function Row({ thread: t, name, text, onSelect }: { thread: ThreadWithMeta; name: string; text: string; onSelect: () => void }) {
  const replies = Math.max(0, t.event_count - 1);
  const facts = [replies > 0 && plural(replies, "reply", "replies"), needsClosing(t) && "needs closing", t.visibility === "shared" && "visitors can see it"].filter(Boolean);
  return (
    <li>
      <Button type="button" variant="ghost" data-thread={t.id} onClick={onSelect} className="-mx-1 grid h-auto w-[calc(100%+0.5rem)] grid-cols-[minmax(0,1fr)] items-stretch justify-stretch gap-0.5 px-1 py-2.5 text-left font-normal whitespace-normal">
        <span className="flex items-center gap-2">
          <ThreadKindBadge kind={t.kind} />
          <ThreadStatusBadge status={t.status} className="text-xs text-soft-foreground" />
          <span className="ml-auto text-xs whitespace-nowrap text-muted-foreground"><time dateTime={t.last_event_at}>{formatRelative(t.last_event_at)}</time></span>
        </span>
        {t.anchor?.type === "text_quote" && <Quote text={t.anchor.exact} />}
        <span className="line-clamp-2 wrap-anywhere">{text}</span>
        <span className="text-xs text-muted-foreground wrap-anywhere"><bdi>{name}</bdi>{facts.map((f) => ` · ${f}`)}</span>
      </Button>
    </li>
  );
}

/** Puts the cursor on what a view starts with, once it changed: the heading, or where the reader came from. */
export function useViewFocus(key: string, cameFrom: string | null) {
  const root = useRef<HTMLDivElement>(null);
  const was = useRef(key);
  useEffect(() => {
    if (was.current === key) return;
    was.current = key;
    const at = root.current;
    const back = cameFrom && at?.querySelector<HTMLElement>(cameFrom);
    (back || at?.querySelector<HTMLElement>("[data-panel-title]"))?.focus();
  }, [key, cameFrom]);
  return root;
}
