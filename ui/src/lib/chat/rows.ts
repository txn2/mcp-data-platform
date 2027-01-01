import type { ChatMessage } from "@/api/portal/chatTypes";
import { sayDayOf } from "./words";

// How the messages of a chat stand under each other (#3602): by day, those of
// one person together, and a line above what is new.

/** Messages of one person this close together are under one name. */
const TOGETHER_MS = 6 * 60_000;

export type Row<M extends ChatMessage = ChatMessage> =
  | { is: "day"; key: string; text: string }
  | { is: "new"; key: string }
  | { is: "message"; key: string; message: M; /** It has the name above it. */ named: boolean };

interface RowsOptions {
  /** What was read: the first message of somebody else after this place has the line above it. */
  readTo?: number;
  /** There are messages before these, so what is new may begin among them. */
  earlier?: boolean;
  /** None of those is from after this place. */
  after?: number;
  /** Every message has its name, as on a phone. */
  apart?: boolean;
  now?: Date;
}

const dayOf = (at: string) => new Date(at).toDateString();

function goOn(was: ChatMessage | undefined, now: ChatMessage): boolean {
  if (!was || was.deleted || now.deleted) return false;
  const same = was.by.email === now.by.email && was.sent_with === now.sent_with;
  return same && Date.parse(now.at) - Date.parse(was.at) < TOGETHER_MS;
}

/** The first message that is new, where that is known. */
function firstNew(messages: ChatMessage[], { readTo, earlier = false, after = Infinity }: RowsOptions): ChatMessage | undefined {
  if (readTo === undefined || (earlier && Math.min(after, messages[0]?.seq ?? 0) > readTo)) return undefined;
  return messages.find((m) => m.seq > readTo && !m.mine);
}

export function rowsOf<M extends ChatMessage>(messages: M[], options: RowsOptions = {}): Row<M>[] {
  const { apart = false, now = new Date() } = options;
  const rows: Row<M>[] = [];
  const fresh = firstNew(messages, options);
  let was: ChatMessage | undefined;
  for (const m of messages) {
    if (!was || dayOf(was.at) !== dayOf(m.at)) {
      rows.push({ is: "day", key: `day-${dayOf(m.at)}`, text: sayDayOf(new Date(m.at), now) });
      was = undefined;
    }
    if (m === fresh) {
      rows.push({ is: "new", key: "new" });
      was = undefined;
    }
    rows.push({ is: "message", key: m.key ?? m.id, message: m, named: apart || !goOn(was, m) });
    was = m;
  }
  return rows;
}
