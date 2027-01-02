import type { ReactNode } from "react";
import { GENERAL, type ChatMessage } from "@/api/portal/chatTypes";
import { useChat, useChats } from "@/api/portal/hooks/chats";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { usePlaceName } from "@/lib/goBack";
import { useOwnHeading } from "@/lib/pageHeading";
import { cn } from "@/lib/utils";
import { CHAT, chatIn, isBeside, placeIn, toChat, type Navigate } from "./address";
import { ChatView } from "./ChatView";
import { ChatList } from "./list/ChatList";
import { NewMessage } from "./NewMessage";
import { TopicFrom, useTopicFrom } from "./TopicFrom";

/** The columns: the list, the chat, and what is open beside it. They answer to the room there is, not to the window. */
const COLUMNS = {
  two: "grid-cols-[240px_minmax(0,1fr)] @min-[816px]/chat:grid-cols-[264px_minmax(0,1fr)] @min-[1016px]/chat:grid-cols-[290px_minmax(0,1fr)]",
  three: "grid-cols-[240px_minmax(0,1fr)] @min-[816px]/chat:grid-cols-[264px_minmax(0,1fr)_300px] @min-[1016px]/chat:grid-cols-[290px_minmax(0,1fr)_340px]",
};

/** The channels and chats of the reader, and the one that is open (#3602, #3603, #3611): General until they choose. On a phone it is the list or one of them. */
export function ChatPage({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  useOwnHeading();
  const phone = useIsMobile();
  const chosen = chatIn(route);
  const id = chosen || (phone ? "" : GENERAL);
  const { data: open } = useChat(id);
  const { data: list } = useChats();
  const direct = list?.direct.on;
  usePlaceName(open?.name);
  const base = toChat(chosen);
  const start = () => onNavigate(`${base}?new=1`);
  return (
    <div data-fills-page className="@container/chat flex min-h-0 flex-1 flex-col">
      <Columns phone={phone} id={id} beside={isBeside(placeIn(currentPath))}>
        {(!phone || !id) && <ChatList open={open} openId={id} onNew={start} onNavigate={onNavigate} />}
        {id && <OneChat key={id} id={id} path={currentPath} phone={phone} onNavigate={onNavigate} />}
      </Columns>
      {direct && <Starting path={currentPath} base={base} onNavigate={onNavigate} />}
    </div>
  );
}

function Columns({ phone, id, beside, children }: { phone: boolean; id: string; beside: boolean; children: ReactNode }) {
  return (
    <>
      {phone && id && <h1 className="sr-only">Chat</h1>}
      <div className={cn("grid min-h-0 flex-1 grid-rows-[minmax(0,1fr)]", phone ? "grid-cols-[minmax(0,1fr)]" : COLUMNS[id && beside ? "three" : "two"])}>{children}</div>
    </>
  );
}

/** Choosing who to write to, where the address asks for it. */
function Starting({ path, base, onNavigate }: { path: string; base: string; onNavigate: Navigate }) {
  const { start } = placeIn(path);
  if (!start) return null;
  const go = (to: string) => onNavigate(to, { replace: true });
  return <NewMessage to={start === "1" ? undefined : start} onClose={() => go(base)} onStarted={(chat) => go(toChat(chat))} />;
}

function OneChat({ id, path, phone, onNavigate }: { id: string; path: string; phone: boolean; onNavigate: Navigate }) {
  const { data: chat } = useChat(id);
  const { feedback } = usePortalAccess();
  const topic = useTopicFrom();
  // Topics belong to the Feedback area, and an archived project takes no more of them.
  const takes = feedback && chat?.kind === "project" && chat.can.write;
  return (
    <>
      <ChatView id={id} place={placeIn(path)} base={toChat(id)} onBack={phone ? () => onNavigate(CHAT) : undefined} onTopic={takes ? (m: ChatMessage) => topic.start(m) : undefined} onNavigate={onNavigate} />
      <TopicFrom project={id} {...topic} onNavigate={onNavigate} />
    </>
  );
}
