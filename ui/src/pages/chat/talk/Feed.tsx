import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import { ArrowDown, ArrowUp, Hash } from "lucide-react";

import type { Chat } from "@/api/portal/chatTypes";
import type { useTalk } from "@/api/portal/hooks/chatTalk";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { isChannel } from "@/lib/chat/list";
import { rowsOf, type Row } from "@/lib/chat/rows";
import { keyOf, type Shown } from "@/lib/chat/shown";
import { plainText, sayWhoReads } from "@/lib/chat/words";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { ChatPicture } from "../ChatPicture";
import { useChatPlace } from "../place";
import { Message } from "./Message";
import type { useFeedPlace } from "./useFeedPlace";

interface FeedProps {
  talk: ReturnType<typeof useTalk>;
  messages: Shown[];
  place: ReturnType<typeof useFeedPlace>;
  readTo?: number;
  /** The message to go to. */
  sought: string;
  /** Something is open beside the chat. */
  beside: boolean;
  /** The message that the address names, which is set apart. */
  marked: string;
  onQuote: (text: string) => void;
}

/** What was said in a chat, the newest last. */
export function Feed({ talk, messages, place, readTo, sought, beside, marked, onQuote }: FeedProps) {
  const { phone } = useChatPlace();
  const { earlier, after } = talk.data ?? {};
  const rows = useMemo(() => rowsOf(messages, { readTo, earlier, after, apart: phone }), [messages, readTo, earlier, after, phone]);
  const { at, onFocus, onKeyDown } = useStops(messages, place.box);
  useArrival({ talk, rows, place, sought, beside });
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div ref={place.box} role="log" aria-label="Messages" aria-live="off" aria-busy={talk.isPending || undefined} onScroll={place.onScroll} onFocus={onFocus} onKeyDown={onKeyDown} className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain [overflow-anchor:none]">
        <div ref={place.inner} className="mt-auto flex flex-col pt-2.5 pb-1.5">
          <Before talk={talk} none={messages.length === 0} />
          {rows.map((r) => (r.is === "message"
            ? <Message key={r.key} message={r.message} named={r.named} sought={r.message.id === marked} stop={at === keyOf(r.message)} onQuote={onQuote} />
            : <Rule key={r.key} isNew={r.is === "new"}>{r.is === "new" ? "New" : r.text}</Rule>))}
          {talk.data?.later && <More talk={talk} where="after" />}
        </div>
      </div>
      <Heard messages={messages} />
      <Jump talk={talk} messages={messages} place={place} />
    </div>
  );
}

/** Above the messages: the way to earlier ones, or the start of the chat. */
function Before({ talk, none }: Pick<FeedProps, "talk"> & { none: boolean }) {
  const { chat } = useChatPlace();
  if (talk.isPending) return <div className="px-4"><Loading /></div>;
  if (!talk.data) return <div className="px-4"><NotLoaded what="The messages" still="What you write is kept." onRetry={() => void talk.refetch()} /></div>;
  return talk.data.earlier ? <More talk={talk} where="before" /> : <Top chat={chat} none={none} />;
}

export function Rule({ isNew = false, children }: { isNew?: boolean; children: React.ReactNode }) {
  const line = cn("h-px flex-1", isNew ? "bg-primary" : "bg-border");
  return (
    <div role="separator" data-new={isNew || undefined} aria-label={typeof children === "string" ? children : undefined} className={cn("flex items-center gap-2.5 px-3 pt-2 pb-1 text-xs md:px-4", isNew ? "font-semibold text-link" : "text-muted-foreground")}>
      <span aria-hidden className={line} /><span>{children}</span><span aria-hidden className={line} />
    </div>
  );
}

/** Above the first message: whose chat it is, and who can read it. */
function Top({ chat, none }: { chat: Chat; none: boolean }) {
  if (isChannel(chat)) {
    return (
      <div className="grid justify-items-start gap-1.5 px-3 pt-4 pb-2.5 md:px-4">
        <span aria-hidden className="mb-1.5 inline-flex size-12 items-center justify-center rounded-lg bg-selected text-link"><Hash className="size-6.5" /></span>
        <b className="text-xl font-semibold wrap-anywhere">This is <bdi>{chat.name}</bdi></b>
        <span className="text-muted-foreground wrap-anywhere">{sayWhoReads(chat)}</span>
      </div>
    );
  }
  return (
    <div className="flex items-center gap-3 px-3 pt-4 pb-2 md:px-4">
      <ChatPicture chat={chat} />
      <span className="min-w-0 wrap-anywhere">
        <b className="block font-semibold"><bdi>{chat.name}</bdi></b>
        <span className="text-muted-foreground">{sayWhoReads(chat)}</span>
        {none && chat.can.write && <span className="block text-muted-foreground">Nobody wrote here yet.</span>}
      </span>
    </div>
  );
}

const WAYS = { before: { label: "Show earlier messages", icon: ArrowUp }, after: { label: "Show later messages", icon: ArrowDown } };

function More({ talk: { more }, where }: Pick<FeedProps, "talk"> & { where: "before" | "after" }) {
  const { label, icon: Icon } = WAYS[where];
  return (
    <div className="grid justify-items-center gap-1 px-4 py-1.5">
      <Button type="button" variant="outline" size="sm" busy={more.isPending && more.variables === where && "Loading…"} onClick={() => more.mutate(where)}><Icon aria-hidden />{label}</Button>
      {more.isError && more.variables === where && <p role="alert" className="text-xs text-destructive">They could not be loaded. Try again in a moment.</p>}
    </div>
  );
}

/** The way to what is further down: what the reader has not read there, or the newest messages. */
function Jump({ talk, messages, place }: Pick<FeedProps, "talk" | "messages" | "place">) {
  const { chat } = useChatPlace();
  const low = messages.findIndex((m) => keyOf(m) === place.seen);
  const below = low < 0 ? 0 : messages.slice(low + 1).filter((m) => !m.mine && m.seq > chat.read_seq).length;
  const later = talk.data?.later;
  if (!later && (place.atEnd || below === 0)) return null;
  const go = () => {
    if (!later) return place.toEnd();
    talk.go.mutate(undefined, { onSuccess: () => place.toEnd(), onError: () => toast({ text: "The newest messages could not be loaded. Try again in a moment." }) });
  };
  return (
    <Button type="button" busy={talk.go.isPending && "Loading…"} className="absolute bottom-2 left-1/2 z-3 -translate-x-1/2 rounded-full shadow-lg" onClick={go}>
      <ArrowDown aria-hidden />{later ? "Go to the newest" : plural(below, "new message")}
    </Button>
  );
}

const messageAt = (el: EventTarget | null) => (el instanceof Element ? el.closest<HTMLElement>("[data-message]") : null);

/** Tab stops at one message, with its buttons: the one it was at, or the last. The arrows go from message to message. */
export function useStops(messages: Shown[], box: RefObject<HTMLElement | null>) {
  const [chosen, setChosen] = useState<string>();
  const last = messages[messages.length - 1];
  const at = messages.some((m) => keyOf(m) === chosen) ? chosen : last && keyOf(last);
  const onKeyDown = (e: KeyboardEvent) => {
    const row = messageAt(e.target);
    if (!row || e.target !== row) return;
    const rows = [...(box.current?.querySelectorAll<HTMLElement>("[data-message]") ?? [])];
    const now = rows.indexOf(row);
    const next = { ArrowUp: now - 1, ArrowDown: now + 1, Home: 0, End: rows.length - 1 }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    rows[Math.max(0, Math.min(next, rows.length - 1))]?.focus();
  };
  return { at, onKeyDown, onFocus: (e: { target: EventTarget | null }) => setChosen(messageAt(e.target)?.dataset["message"]) };
}

/** Reads out what others write while the chat is open. Earlier messages that are loaded are not new. */
export function Heard({ messages }: { messages: Shown[] }) {
  const { names } = useChatPlace();
  const highest = messages.reduce((n, m) => (m.unsent ? n : Math.max(n, m.seq)), 0);
  const known = useRef(highest);
  const [said, setSaid] = useState<{ of: string[]; text: string }>({ of: [], text: "" });
  useEffect(() => {
    const fresh = known.current === 0 ? [] : messages.filter((m) => m.seq > known.current && !m.mine);
    known.current = Math.max(known.current, highest);
    if (fresh.length > 0) setSaid({ of: fresh.map((m) => m.id), text: fresh.map((m) => `${m.by.name}: ${plainText(m.text, names) || "A file"}`).join(". ") });
  }, [messages, highest, names]);
  // What was deleted since is nowhere on the page.
  const gone = messages.some((m) => m.deleted && said.of.includes(m.id));
  return <p role="status" className="sr-only">{gone ? "" : said.text}</p>;
}

const isIn = (box: Element, el: Element) => {
  const [all, one] = [box.getBoundingClientRect(), el.getBoundingClientRect()];
  return one.top >= all.top && one.bottom <= all.bottom;
};

/** Where the chat opens: at the message that is asked for, at the first new one, or at its end. */
function useArrival({ talk, rows, place: { box, open, to, toEnd }, sought, beside }: Pick<FeedProps, "talk" | "place" | "sought" | "beside"> & { rows: Row<Shown>[] }) {
  const loaded = talk.data !== undefined;
  const arrived = useRef(false);
  const { mutate } = talk.go;
  useEffect(() => {
    if (!loaded || arrived.current) return;
    arrived.current = true;
    if (sought) toEnd();
    else open();
  }, [loaded, sought, open, toEnd]);
  const tried = useRef("");
  const shown = useRef("");
  /** What the chat was opened at. The reader is back there once what was beside it is closed, wherever they scrolled. */
  const own = useRef("");
  const was = useRef(beside);
  useEffect(() => {
    const closed = was.current && !beside;
    was.current = beside;
    if (closed && own.current === sought) shown.current = sought;
    if (!beside) own.current = sought;
  }, [beside, sought]);
  useEffect(() => {
    if (!loaded || !sought || shown.current === sought) return;
    const el = document.getElementById(`message-${sought}`);
    if (el && box.current?.contains(el)) {
      shown.current = sought;
      // What was pressed stays where it is.
      if (!isIn(box.current, el)) to(el, "center");
      if (document.activeElement === document.body) el.focus({ preventScroll: true });
    } else if (tried.current !== sought) {
      tried.current = sought;
      mutate(sought, { onError: () => { toast({ text: "That message is not there any longer." }); toEnd(); } });
    }
  }, [loaded, sought, rows, box, to, toEnd, mutate]);
}
