import type { ChatMessage, ChatPage, ChatReplies } from "@/api/portal/chatTypes";

// The messages of a chat that a page has read, and how what comes later joins
// them (#3602). Nothing here asks the server.

/** A run of messages without a gap, the oldest first, and up to which change all of them are known. */
export interface Talk extends ChatPage {
  /** It was read from this place on, so nothing is missing between that and its first message. */
  after?: number;
}

const newer = (was: ChatMessage, now: ChatMessage) => (now.change >= was.change ? now : was);

/** Puts messages in their places. Of two states of one message the later one stays. */
function join(was: ChatMessage[], more: ChatMessage[]): ChatMessage[] {
  const byId = new Map(was.map((m) => [m.id, m]));
  for (const m of more) byId.set(m.id, byId.has(m.id) ? newer(byId.get(m.id)!, m) : m);
  return [...byId.values()].sort((a, b) => a.seq - b.seq);
}

const ends = ({ messages }: Talk) => ({ first: messages[0]?.seq ?? 0, last: messages[messages.length - 1]?.seq ?? 0 });

/** The same run with the messages before or after it. What changed meanwhile in the rest of it is not known yet. */
export const withPage = (talk: Talk, page: ChatPage, where: "before" | "after"): Talk => ({
  after: talk.after,
  messages: join(talk.messages, page.messages),
  earlier: where === "before" ? page.earlier : talk.earlier,
  later: where === "after" ? page.later : talk.later,
  change: talk.change,
});

/** Whether the run still has the message that more was asked for from. Another part of the chat may be shown by now. */
export const hasEdge = (talk: Talk, edge: ChatMessage | undefined): boolean => (edge ? talk.messages.some((m) => m.id === edge.id) : talk.messages.length === 0);

/** Whether somebody else wrote after a place. */
export const wroteAfter = (messages: ChatMessage[], after: number): boolean => messages.some((m) => !m.mine && m.seq > after);

/** Whether the run begins only after what was read, with something new before it. */
export const beginsLate = (page: ChatPage, read: number): boolean => read > 0 && page.earlier && (page.messages[0]?.seq ?? 0) > read && wroteAfter(page.messages, read);

/** Whether a message that the page does not have belongs in the run: not where a part between them is missing. */
function belongs(talk: Talk, m: ChatMessage): boolean {
  const { first, last } = ends(talk);
  if (m.seq > last) return !talk.later;
  return m.seq > first || !talk.earlier;
}

/** A message with a reply that it does not count yet. */
function counted(m: ChatMessage, reply: ChatMessage): ChatMessage {
  const was = m.thread ?? { count: 0, last_at: "", people: [], last_seq: 0 };
  if (reply.deleted || reply.seq <= was.last_seq) return m;
  const people = [...was.people.filter((p) => p.email !== reply.by.email), reply.by].slice(-3);
  return { ...m, thread: { count: was.count + 1, last_at: reply.at, last_seq: reply.seq, people } };
}

/** What was written, changed, reacted to or deleted since. */
export function withChanges(talk: Talk, changed: ChatMessage[]): Talk {
  const has = new Set(talk.messages.map((m) => m.id));
  const replies = changed.filter((m) => m.reply_to).sort((a, b) => a.seq - b.seq);
  const top = changed.filter((m) => !m.reply_to && (has.has(m.id) || belongs(talk, m)));
  const messages = join(talk.messages, top).map((m) => replies.filter((r) => r.reply_to === m.id).reduce(counted, m));
  return { ...talk, messages, change: Math.max(talk.change, ...changed.map((m) => m.change)) };
}

/** One message as the server answered it. What others changed meanwhile is still asked for. */
export const withOne = (talk: Talk, message: ChatMessage): Talk => ({ ...withChanges(talk, [message]), change: talk.change });

/** The same for an open thread. */
export function threadWith(thread: ChatReplies, changed: ChatMessage[]): ChatReplies {
  const own = changed.find((m) => m.id === thread.message.id);
  return {
    message: own ? newer(thread.message, own) : thread.message,
    replies: join(thread.replies, changed.filter((m) => m.reply_to === thread.message.id)),
  };
}

/** The place of the newest thing the page knows of, replies included. */
export const newestSeq = (messages: ChatMessage[]): number => messages.reduce((n, m) => Math.max(n, m.seq, m.thread?.last_seq ?? 0), 0);
