import { useWaiting } from "@/api/portal/hooks";
import { useMyWorkCount } from "@/api/portal/hooks/work";
import { plural } from "@/lib/values";

/** What a nav item says about work waiting in its section. */
export interface NavBadge {
  count: number;
  /** What the number counts, in words: read out, and shown when pointed at. */
  label: string;
}

/** inboxBadge counts what waits on the reader by name (#2907, #3600). */
const inboxBadge = (waiting: number): NavBadge => ({ count: waiting, label: waiting > 0 ? `${plural(waiting, "item")} ${waiting === 1 ? "needs" : "need"} your attention` : "" });

/** workBadge counts the work assigned to the reader that is overdue or due today (#3261, #3709). */
const workBadge = (due: number): NavBadge => ({ count: due, label: due > 0 ? `${plural(due, "work item")} overdue or due today` : "" });

/**
 * useNavBadges counts the work waiting on the reader in the sections that
 * accumulate any, keyed by nav path. work is whether the reader has the Work
 * page: a person of an external persona does not, and is not asked for its
 * count.
 *
 * The portal sends no push notifications, so the bar is where someone finds
 * out that something needs them without opening the page (#617, #2907). It
 * counts only what waits on them: what any one of a group may answer, such as
 * an insight to review, is counted where it is listed (#3600).
 */
export function useNavBadges(work = false): Record<string, NavBadge> {
  // The one count the Inbox's Waiting for you tab and Home show (#2907).
  const waiting = useWaiting().data?.total ?? 0;
  const due = useMyWorkCount(work).data?.due ?? 0;
  return { "/feedback": inboxBadge(waiting), "/work": workBadge(work ? due : 0) };
}
