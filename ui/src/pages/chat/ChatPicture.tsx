import { Hash, Users } from "lucide-react";

import type { Chat, ChatPerson } from "@/api/portal/chatTypes";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { isChannel } from "@/lib/chat/list";
import { otherOf } from "@/lib/chat/words";
import { cn } from "@/lib/utils";

type Size = "small" | "large";

/** The picture of somebody, with a dot while they have the portal open. */
export function Somebody({ person: { name, email, here }, size = "large" }: { person: ChatPerson; size?: Size }) {
  return (
    <span className="relative inline-flex shrink-0">
      <PersonPicture name={name} email={email} size={size} />
      {here && <span className={cn("absolute -right-px -bottom-px rounded-full border-2 border-card bg-ok", size === "large" ? "size-2.75" : "size-2.25")}><span className="sr-only">Has the portal open</span></span>}
    </span>
  );
}

/** The picture of a chat: the sign of a channel, the other person, or several people. */
export function ChatPicture({ chat, size = "large" }: { chat: Pick<Chat, "kind" | "people">; size?: Size }) {
  if (isChannel(chat)) return <Hash aria-hidden className={cn("shrink-0 text-muted-foreground", size === "large" ? "size-4.5" : "size-4")} />;
  const other = otherOf(chat);
  return other ? <Somebody person={other} size={size} /> : <KindPicture icon={Users} size={size} />;
}
