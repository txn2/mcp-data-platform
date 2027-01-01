import { Fragment, useEffect, useMemo, useRef, useState, type RefObject } from "react";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { useSeenAnswers } from "@/api/portal/hooks/chatAnswers";
import { useThread } from "@/api/portal/hooks/chatTalk";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { threadDraft } from "@/lib/chat/drafts";
import { outbox, type Unsent } from "@/lib/chat/outbox";
import { keyOf, withUnsent, type Shown } from "@/lib/chat/shown";
import { sayReplies, sayWhyNot } from "@/lib/chat/words";
import { useLooksHere } from "@/lib/live/front";
import { ChatBox, type ChatBoxHandle } from "../box/ChatBox";
import { useChatPlace } from "../place";
import { Heard, Rule, useStops } from "./Feed";
import { Message } from "./Message";
import { Side } from "./Side";
import { useFeedPlace } from "./useFeedPlace";

interface ThreadProps {
  /** The message it is about. */
  root: string;
  unsent: Unsent[];
  /** The reply that the address names. */
  sought: string;
  onClose: () => void;
}

const isGone = (e: unknown) => (e as { status?: number } | null)?.status === 404;
const NONE: Shown[] = [];

/** A message and its replies, beside the chat. */
export function Thread({ root, unsent, sought, onClose }: ThreadProps) {
  const { chat, me, phone, waiting } = useChatPlace();
  const { data, error, refetch } = useThread(chat.id, root);
  const box = useRef<ChatBoxHandle>(null);
  const replies = useMemo(() => (data ? withUnsent(data.replies, unsent, me) : NONE), [data, unsent, me]);
  const place = useFeedPlace(replies);
  // The first reply that waited when it was opened. The line above it stays.
  const [fresh] = useState(() => waiting.filter((r) => r.thread === root).pop()?.message ?? "");
  useSeenAnswers(chat.id, root, waiting, useLooksHere() && data !== undefined);
  useSought(sought || fresh, place, data !== undefined);
  return (
    <Side name="Thread" title="Thread" about={<>in <bdi>{chat.name}</bdi></>} onClose={onClose}>
      <div ref={place.box} role="log" aria-label="Thread" aria-live="off" onScroll={place.onScroll} className="min-h-0 flex-1 overflow-y-auto overscroll-contain [overflow-anchor:none]">
        <div ref={place.inner} className="flex flex-col py-2">
          {data ? <Said top={data.message} count={data.replies.length} replies={replies} fresh={fresh} sought={sought} within={place.box} onQuote={(text) => box.current?.quote(text)} /> : <NoReplies error={error} onRetry={() => void refetch()} />}
        </div>
      </div>
      <Heard messages={replies} />
      <div className="shrink-0 px-2 pb-2 md:px-4 md:pb-2.5">
        {!chat.can.write && <p className="text-muted-foreground">{sayWhyNot(chat)}</p>}
        {chat.can.write && data && <ChatBox ref={box} draft={threadDraft(chat.id, root)} label="Write a reply" placeholder="Write a reply" send="Reply" narrow focus={!phone} onCancel={onClose} onSend={(m) => { outbox.add({ chat: chat.id, reply_to: root, ...m }); place.toEnd(); }} />}
      </div>
    </Side>
  );
}

/** They are on their way, or why they are not there. */
function NoReplies({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return (
    <div className="px-4">
      {!error && <Loading />}
      {Boolean(error) && (isGone(error) ? <Say small title="This message is not there any longer" /> : <NotLoaded small what="The thread" onRetry={onRetry} />)}
    </div>
  );
}

interface SaidProps {
  top: ChatMessage;
  count: number;
  replies: Shown[];
  /** The first new one. */
  fresh: string;
  sought: string;
  within: RefObject<HTMLElement | null>;
  onQuote: (text: string) => void;
}

/** The message, and each reply with the name of who wrote it. */
function Said({ top, count, replies, fresh, sought, within, onQuote }: SaidProps) {
  const all = useMemo<Shown[]>(() => [top, ...replies], [top, replies]);
  const { at, onFocus, onKeyDown } = useStops(all, within);
  return (
    <div className="contents" onFocus={onFocus} onKeyDown={onKeyDown}>
      <Message message={top} named inThread quiet stop={at === keyOf(top)} />
      <Rule>{count > 0 ? sayReplies(count) : "No replies yet"}</Rule>
      {replies.map((m) => (
        <Fragment key={keyOf(m)}>
          {m.id === fresh && <Rule isNew>New</Rule>}
          <Message message={m} named inThread sought={m.id === sought} stop={at === keyOf(m)} onQuote={onQuote} />
        </Fragment>
      ))}
    </div>
  );
}

/** Goes to the reply that a link names, once it is there. */
function useSought(sought: string, { box, to, toEnd }: ReturnType<typeof useFeedPlace>, loaded: boolean) {
  useEffect(() => {
    if (!loaded) return;
    const el = sought ? document.getElementById(`message-${sought}`) : null;
    if (el && box.current?.contains(el)) to(el, "center");
    else toEnd();
  }, [loaded, sought, box, to, toEnd]);
}
