import type { ReactionKind } from "./types";

// Chats as the server answers them (#3602, #3603): the one of each project, and
// those between people.

export type ChatKind = "project" | "direct";

/** What the reader is alerted about in a chat. */
export type AlertLevel = "all" | "me" | "none";

export interface ChatPerson {
  email: string;
  name: string;
  /** Has the portal open now. */
  here?: boolean;
  /** Has no account any longer, or no access. */
  left?: boolean;
}

/** The newest message of a chat, as a list says it. */
export interface ChatLast {
  seq: number;
  by: ChatPerson;
  mine: boolean;
  /** Without formatting, and "" for only files. */
  text: string;
  at: string;
  files: number;
}

export interface Chat {
  /** The project's id, or the chat's own between people. */
  id: string;
  kind: ChatKind;
  name: string;
  /** Between people: the others. Of a project: nobody, since its team is who is in it. */
  people: ChatPerson[];
  /** Everybody in it, with the reader. */
  people_count: number;
  project?: { id: string; name: string; archived: boolean };
  last?: ChatLast;
  /** What others wrote since the reader read it. */
  unread: number;
  /** One of those names the reader. */
  named: boolean;
  read_seq: number;
  level: AlertLevel;
  /** moderate: may delete what others wrote. */
  can: { write: boolean; moderate: boolean };
  why_not?: "archived" | "left";
  /** The highest change number in it. */
  change?: number;
  /** The place of the newest message that an unread notice in the Inbox is about. Only one chat that is asked for has it. */
  told?: number;
}

export interface ChatFile {
  id: string;
  name: string;
  type: string;
  size: number;
  /** It can be shown in its place. */
  picture?: boolean;
  /** Where its content is. "" once it was deleted elsewhere, or cannot be read. */
  href: string;
  /** Of a project's chat: the file in the project's Resources. */
  resource?: string;
}

export interface ChatReaction {
  reaction: ReactionKind;
  /** Addresses, in the order given. */
  by: string[];
}

/** The replies to a message, as the message says them. */
export interface ChatThread {
  count: number;
  last_at: string;
  /** At most three. */
  people: ChatPerson[];
  last_seq: number;
}

export interface ChatMessage {
  id: string;
  /** Its place in the chat, replies included. */
  seq: number;
  /** Rises in the chat with everything that is written, changed, reacted to or deleted. */
  change: number;
  chat: string;
  by: ChatPerson;
  mine: boolean;
  /** What wrote it for the person: "Claude". */
  sent_with?: string;
  /** Markdown. "" for only files, and once it is deleted. */
  text: string;
  files: ChatFile[];
  reactions: ChatReaction[];
  at: string;
  edited_at?: string;
  deleted?: { at: string; by: ChatPerson };
  /** The message it answers in a thread. */
  reply_to?: string;
  thread?: ChatThread;
  /** What the page that sent it named it. */
  key?: string;
}

/** The chats of the reader, and whether people can write to each other here. */
export interface ChatList {
  chats: Chat[];
  direct: { on: boolean; why?: string };
}

/** Some of the messages of a chat, the oldest first. Replies are in their threads. */
export interface ChatPage {
  messages: ChatMessage[];
  earlier: boolean;
  later: boolean;
  change: number;
}

/** Where a reply for the reader stands. */
export interface NewReply {
  /** The message it answers. */
  thread: string;
  message: string;
  seq: number;
}

export interface ChatReplies {
  message: ChatMessage;
  replies: ChatMessage[];
}

export interface ChatAbout {
  /** Everybody in it, with the reader. */
  people: ChatPerson[];
  files: (ChatFile & { at: string; by: ChatPerson; message: string })[];
  /** The numbers of the work items named in it, as they were written. */
  work: string[];
  /** After how many days messages are deleted. Left out where they are kept. */
  kept_days?: number;
}

/** A message that holds what was searched for. */
export interface ChatHit {
  chat: Omit<Chat, "last">;
  message: ChatMessage;
  excerpt: string;
}

export interface NewChatMessage {
  text: string;
  files?: string[];
  reply_to?: string;
  key: string;
}
