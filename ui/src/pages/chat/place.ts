import { createContext, useContext } from "react";

import type { Chat, ChatFile, ChatMessage, ChatPerson, NewReply } from "@/api/portal/chatTypes";
import type { WorkRefs } from "@/components/feedback/CommentBody";

/** What every part of an open chat needs to know of it. */
export interface ChatPlaceValue {
  chat: Chat;
  me: ChatPerson;
  /** One column, and every message with its name and its buttons. */
  phone: boolean;
  /** Names by address, in small letters. */
  names: Record<string, string>;
  /** The work items a message can name. */
  refs?: WorkRefs;
  /** There is no connection, so nothing that is there can be changed. */
  offline: boolean;
  /** Where the chat is opened, without anything beside it. */
  base: string;
  /** The replies for the reader that they did not see yet, the newest first. */
  waiting: NewReply[];
  onThread: (message: string) => void;
  /** Marks a message, and what came after it, as new. */
  onUnread: (message: ChatMessage) => void;
  /** Starts a topic from a message. Left out where there are no topics. */
  onTopic?: (message: ChatMessage) => void;
  onSave: (file: ChatFile) => void;
  /** The message the reader asked to change from the box. */
  toChange?: { id: string };
}

export const ChatPlace = createContext<ChatPlaceValue | null>(null);

export function useChatPlace(): ChatPlaceValue {
  const place = useContext(ChatPlace);
  if (!place) throw new Error("This is a part of an open chat.");
  return place;
}

/** A name for an address, or the address. */
export const nameOf = (names: Record<string, string>, email: string): string => names[email.toLowerCase()] || email;
