import type { ChatMessage, ChatPerson } from "@/api/portal/chatTypes";
import type { Unsent } from "./outbox";

/** A message as it is drawn: one the server has, or one on its way there. */
export type Shown = ChatMessage & { unsent?: Unsent };

/** The messages the server has, and after them the ones that are on their way. Each is there once, whatever arrives first. */
export function withUnsent(messages: ChatMessage[], unsent: Unsent[], me: ChatPerson): Shown[] {
  const there = new Set(messages.map((m) => m.key));
  const own = unsent.filter((u) => !there.has(u.key));
  if (own.length === 0) return messages;
  return [...messages, ...own.map((u): Shown => ({
    id: u.key, key: u.key, seq: Number.MAX_SAFE_INTEGER, change: 0, chat: u.chat, by: me, mine: true, text: u.text, files: u.files, reactions: [], at: u.at, reply_to: u.reply_to, unsent: u,
  }))];
}

/** What a message is known by on the page: the same before the server has it and after. */
export const keyOf = (m: Pick<ChatMessage, "id" | "key">): string => m.key ?? m.id;
