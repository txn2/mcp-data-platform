import { useWaiting } from "@/api/portal/hooks";
import { useUnreadChats } from "@/api/portal/hooks/chats";
import { useMyWorkCount } from "@/api/portal/hooks/work";
import { plural } from "@/lib/values";

/** What a nav item says about work waiting in its section. */
export interface NavBadge {
  count: number;
  /** What the number counts, in words: read out, and shown when pointed at. */
  label: string;
}

/** A count that is not there yet, or of a page the reader does not have, is none. */
const shown = (has: boolean, count = 0): number => (has ? count : 0);

/** inboxBadge counts what waits on the reader by name (#2907, #3600). */
const inboxBadge = (waiting: number): NavBadge => ({ count: waiting, label: waiting > 0 ? `${plural(waiting, "item")} ${waiting === 1 ? "needs" : "need"} your attention` : "" });

/** workBadge counts the work assigned to the reader that is overdue or due today (#3261, #3709). */
const workBadge = (due: number): NavBadge => ({ count: due, label: due > 0 ? `${plural(due, "work item")} overdue or due today` : "" });

/** chatBadge counts the messages others wrote since the reader read the chats they are alerted about (#3602). */
const chatBadge = (unread: number): NavBadge => ({ count: unread, label: unread > 0 ? plural(unread, "unread message") : "" });

/**
 * useNavBadges counts the work waiting on the reader in the sections that
 * accumulate any, keyed by nav path. work and chat are whether the reader has
 * those pages: the count of a page they do not have is not asked for.
 *
 * The bar is where someone finds out that something needs them without opening
 * the page (#617, #2907), as soon as it does (#3601). It counts only what waits
 * on them: what any one of a group may answer, such as
 * an insight to review, is counted where it is listed (#3600).
 */
export function useNavBadges(work = false, chat = work): Record<string, NavBadge> {
  // The one count the Inbox's Waiting for you tab and Home show (#2907).
  const waiting = useWaiting().data?.total;
  const due = useMyWorkCount(work).data?.due;
  const unread = useUnreadChats(chat).data?.unread;
  return { "/feedback": inboxBadge(shown(true, waiting)), "/chat": chatBadge(shown(chat, unread)), "/work": workBadge(shown(work, due)) };
}
