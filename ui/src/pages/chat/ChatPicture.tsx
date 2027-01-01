import { FolderKanban, Users } from "lucide-react";

import type { Chat, ChatPerson } from "@/api/portal/chatTypes";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { otherOf } from "@/lib/chat/words";

/** The picture of somebody, with a dot while they have the portal open. */
export function Somebody({ person: { name, email, here } }: { person: ChatPerson }) {
  return (
    <span className="relative inline-flex shrink-0">
      <PersonPicture name={name} email={email} size="large" />
      {here && <span className="absolute -right-px -bottom-px size-2.75 rounded-full border-2 border-card bg-ok"><span className="sr-only">Has the portal open</span></span>}
    </span>
  );
}

/** The picture of a chat: its project, the other person, or several people. */
export function ChatPicture({ chat }: { chat: Pick<Chat, "kind" | "people"> }) {
  const other = otherOf(chat);
  if (other) return <Somebody person={other} />;
  return <KindPicture icon={chat.kind === "project" ? FolderKanban : Users} size="large" />;
}
