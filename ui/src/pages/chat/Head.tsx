import { ArrowLeft, Info } from "lucide-react";

import type { Chat, ChatMessage } from "@/api/portal/chatTypes";
import { useWriters } from "@/api/portal/hooks/chats";
import { IconButton } from "@/components/ui/button";
import { isChannel } from "@/lib/chat/list";
import { otherOf, sayWhoIsHere, sayWriting } from "@/lib/chat/words";
import { ChatPicture } from "./ChatPicture";

interface HeadProps {
  chat: Chat;
  messages?: ChatMessage[];
  inProject: boolean;
  about: boolean;
  onBack?: () => void;
  onAbout: () => void;
}

/** Whose chat it is, and whether they are here. */
export function Head({ chat, messages, inProject, about, onBack, onAbout }: HeadProps) {
  const other = otherOf(chat);
  const seen = other && [...(messages ?? [])].reverse().find((m) => m.by.email === other.email);
  const Name = inProject ? "h3" : "h2";
  return (
    <div className="flex min-h-14 shrink-0 items-center gap-2.5 border-b bg-card py-2 pr-2 pl-3">
      {onBack ? <IconButton label="Back to all channels" className="-ml-2" onClick={onBack}><ArrowLeft aria-hidden /></IconButton> : <ChatPicture chat={chat} />}
      <div className="grid min-w-0 flex-1">
        <Name className="truncate text-base font-semibold" title={chat.name}><bdi>{chat.name}</bdi></Name>
        <span className="truncate text-xs text-muted-foreground">{sayWhoIsHere(inProject ? { ...chat, project: undefined } : chat, seen)}</span>
      </div>
      <IconButton label={`About this ${isChannel(chat) ? "channel" : "chat"}`} aria-expanded={about} onClick={onAbout}><Info aria-hidden /></IconButton>
    </div>
  );
}

/** Who is writing now. It always takes its line, so that nothing moves. */
export function Writers({ id }: { id: string }) {
  const people = useWriters(id);
  return <p role="status" className="h-4.5 shrink-0 truncate px-3 text-xs text-muted-foreground md:px-4.5">{sayWriting(people)}</p>;
}
