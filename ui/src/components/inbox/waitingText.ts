import type { WaitingEntry, WaitingKind } from "@/api/portal/hooks/waiting";
import type { StatusTold } from "@/api/portal/types";

// What the Inbox's Waiting on you list says (#2907): each kind's label, how
// long an entry has waited, and the sentences a row reads.

/** KIND_LABEL names each kind on its row. */
export const KIND_LABEL: Record<WaitingKind, string> = {
  approval: "Approval",
  access_request: "Access request",
  feedback: "Feedback",
  mention: "Mention",
  validation: "Validation",
  insight: "Insight",
};

/** KIND_PLURAL names a kind that could not be read. */
const KIND_PLURAL: Record<WaitingKind, string> = {
  approval: "Approval requests",
  access_request: "Access requests",
  feedback: "Feedback threads",
  mention: "Mentions",
  validation: "Validation requests",
  insight: "Insights",
};

/** unavailableText says which kinds could not be read, and that the rest is current. */
export function unavailableText(kinds: WaitingKind[]): string {
  const names = kinds.map((k, i) => (i === 0 ? KIND_PLURAL[k] : KIND_PLURAL[k].toLowerCase()));
  const list = names.length <= 2 ? names.join(" and ") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
  return `${list} could not be loaded. Everything else here is current.`;
}

/** countText heads the list: how many things need the reader. */
export function countText(total: number): string {
  return total === 1 ? "1 thing needs you" : `${total} things need you, newest first`;
}

function clock(d: Date): string {
  return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

/**
 * formatSince says how long ago an entry started waiting: minutes and hours
 * the same day, "Yesterday" with the time, the weekday within a week, then
 * the date.
 */
export function formatSince(iso: string, now: Date = new Date()): string {
  const then = new Date(iso);
  if (Number.isNaN(then.getTime())) return "";
  const mins = Math.floor((now.getTime() - then.getTime()) / 60_000);
  if (mins < 1) return "Just now";
  if (mins < 60) return mins === 1 ? "1 minute ago" : `${mins} minutes ago`;
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const day = 24 * 60 * 60 * 1000;
  if (then.getTime() >= startOfToday) {
    const hours = Math.floor(mins / 60);
    return hours === 1 ? "1 hour ago" : `${hours} hours ago`;
  }
  if (then.getTime() >= startOfToday - day) return `Yesterday, ${clock(then)}`;
  if (then.getTime() >= startOfToday - 6 * day) return then.toLocaleDateString([], { weekday: "long" });
  return then.toLocaleDateString([], { month: "short", day: "numeric" });
}

/** portalPath is the shell's path for a portal link the server wrote. */
export function portalPath(link: string): string {
  return link.startsWith("/portal/") ? link.slice("/portal".length) : link === "/portal" ? "/" : link;
}

/** threadOfLink is the thread a link opens in the Inbox, or null. */
export function threadOfLink(link: string): string | null {
  const m = /^\/portal\/feedback#thread-([A-Za-z0-9_-]+)$/.exec(link);
  return m?.[1] ?? null;
}

const ABOUT_WORD: Record<string, string> = {
  asset: "asset",
  collection: "collection",
  prompt: "prompt",
  resource: "resource",
  knowledge_page: "knowledge page",
  standalone: "General feedback",
};

/** aboutText names what an entry is about: "Q3 forecast", or the kind of item when it has no name. */
export function aboutText(e: WaitingEntry): string {
  if (e.about?.title) return e.about.title;
  const word = ABOUT_WORD[e.about?.type ?? ""];
  return word ? `a ${word}` : "an item";
}

/** repliesText counts a thread's replies after its first message. */
export function repliesText(eventCount: number): string {
  const replies = Math.max(0, eventCount - 1);
  if (replies === 0) return "";
  return replies === 1 ? "1 reply." : `${replies} replies.`;
}

/**
 * toldText says who a status change's notice reaches and when (#2908): the
 * author and the others in the thread who can still open it, when the undo
 * window closes.
 */
export function toldText(n: StatusTold | undefined, author: string): string {
  if (!n || (!n.author && n.others === 0)) return "Nobody else is told.";
  const at = clock(new Date(n.at));
  const others = n.others === 1 ? "1 other person in this thread" : `${n.others} other people in this thread`;
  if (n.author && n.others > 0) return `${author} and ${others} are told at ${at}.`;
  if (n.author) return `${author} is told at ${at}.`;
  const people = n.others === 1 ? "1 person in this thread is" : `${n.others} people in this thread are`;
  return `${people} told at ${at}.`;
}
