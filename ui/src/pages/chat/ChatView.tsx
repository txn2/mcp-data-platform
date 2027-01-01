import { useRef, type ReactNode, type Ref } from "react";
import { MessageSquareOff, MessageSquareText } from "lucide-react";

import type { Chat, ChatMessage } from "@/api/portal/chatTypes";
import { useChat } from "@/api/portal/hooks/chats";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { chatDraft } from "@/lib/chat/drafts";
import { sayWhyNot } from "@/lib/chat/words";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { CHAT, isBare, isBeside, type Navigate, type Place } from "./address";
import { ChatBox, type ChatBoxHandle, type ChatBoxProps } from "./box/ChatBox";
import { Head, Writers } from "./Head";
import { ChatPlace, useChatPlace } from "./place";
import { About } from "./talk/About";
import { Feed } from "./talk/Feed";
import { Thread } from "./talk/Thread";
import { useOpenChat } from "./useOpenChat";

interface ChatViewProps {
  id: string;
  /** What is open beside it, and the message to go to. */
  place: Place;
  /** Its address, with nothing open beside it. */
  base: string;
  /** It is shown in its project, which has its name above it. */
  inProject?: boolean;
  /** Back to the list, on a phone. */
  onBack?: () => void;
  onTopic?: (message: ChatMessage) => void;
  onNavigate: Navigate;
}

const statusOf = (e: unknown) => (e as { status?: number } | null)?.status ?? 0;

/** One chat: what was said in it, where a message is written, and its threads and what is known about it beside it. */
export function ChatView({ id, ...props }: ChatViewProps) {
  const { data, error, refetch } = useChat(id);
  if (statusOf(error) === 404) {
    return (
      <Alone>
        <Say icon={MessageSquareOff} title="Chat not found" actions={!props.inProject && <Button type="button" variant="outline" onClick={() => props.onNavigate(CHAT)}>All chats</Button>}>
          It does not exist, or you are not in it.
        </Say>
      </Alone>
    );
  }
  if (error && !data) return <Alone><NotLoaded what="This chat" onRetry={() => void refetch()} /></Alone>;
  if (!data) return <Alone><Loading /></Alone>;
  return <Open chat={data} {...props} />;
}

const Alone = ({ children }: { children: ReactNode }) => <div className="col-span-full min-w-0 overflow-y-auto p-4 md:p-6">{children}</div>;

/** Where there is no room for both, what is open beside the chat takes its place. */
const GIVES_WAY = "max-md:hidden @max-[816px]/chat:hidden";

interface OpenProps extends Omit<ChatViewProps, "id"> {
  chat: Chat;
}

function Open({ chat, inProject = false, onBack, ...props }: OpenProps) {
  const { place: at, onNavigate } = props;
  const box = useRef<ChatBoxHandle>(null);
  const { value, talk, messages, replies, place, readTo, beside, download, send, onUp } = useOpenChat(chat, props);
  return (
    <ChatPlace.Provider value={value}>
      <section aria-label={`Chat: ${chat.name}`} className={cn("@container/talk relative flex min-h-0 min-w-0 flex-col", isBeside(at) && GIVES_WAY)}>
        <Head chat={chat} messages={talk.data?.messages} inProject={inProject} about={at.about} onBack={onBack} onAbout={beside.onAbout} />
        <Feed talk={talk} messages={messages} place={place} readTo={readTo} sought={at.message || at.thread} beside={isBeside(at)} marked={at.thread ? "" : at.message} onQuote={(text) => box.current?.quote(text)} />
        <NewReplies />
        <Writers id={chat.id} />
        {chat.can.write
          ? <WriteHere box={box} focus={isBare(at) && !inProject} onSend={send} onUp={onUp} />
          : <p className="mx-2 mb-2 shrink-0 rounded-md border bg-card px-3 py-2 text-muted-foreground md:mx-4 md:mb-2.5">{sayWhyNot(chat)}</p>}
      </section>
      {at.thread && <Thread key={at.thread} root={at.thread} unsent={replies} sought={at.message} onClose={beside.close} />}
      {at.about && <About inProject={inProject} onNavigate={onNavigate} onClose={beside.close} />}
      <DownloadStatus download={download} />
    </ChatPlace.Provider>
  );
}

/** The way to the replies that the reader did not see: the chat shows none of them. */
function NewReplies() {
  const { waiting, onThread } = useChatPlace();
  const oldest = waiting[waiting.length - 1];
  return (
    <div role="status" className="grid shrink-0 justify-items-center px-2 md:px-4">
      {oldest && <Button type="button" variant="outline" size="sm" className="mb-1.5 rounded-full text-link" onClick={() => onThread(oldest.thread)}><MessageSquareText aria-hidden />{plural(waiting.length, "new reply", "new replies")}</Button>}
    </div>
  );
}

/** Where a message to everybody in the chat is written. */
function WriteHere({ box, focus, ...on }: { box: Ref<ChatBoxHandle>; focus: boolean } & Pick<ChatBoxProps, "onSend" | "onUp">) {
  const { chat, phone, offline } = useChatPlace();
  return (
    <div className="shrink-0 px-2 pb-2 md:px-4 md:pb-2.5">
      {offline && <p role="status" className="px-1 pb-1 text-xs text-muted-foreground">What you write is sent when there is a connection again.</p>}
      <ChatBox ref={box} draft={chatDraft(chat.id)} label={`Message to ${chat.name}`} placeholder={`Write to ${chat.name}`} send="Send" focus={focus && !phone} {...on} />
    </div>
  );
}
