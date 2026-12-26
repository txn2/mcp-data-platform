import { useWaiting } from "@/api/portal/hooks";
import { useWaitingInsights } from "@/api/portal/hooks/insights";
import { useMyWorkCount } from "@/api/portal/hooks/work";
import { useReviews } from "@/lib/useReviews";
import { sayCount } from "@/lib/values";

/** What a nav item says about work waiting in its section. */
export interface NavBadge {
  count: number;
  /** What the number counts, in words: read out, and shown when pointed at. */
  label: string;
}

/** inboxBadge counts what is waiting on the reader (#2907). */
export function inboxBadge(waiting: number): NavBadge {
  return { count: waiting, label: waiting === 1 ? "1 item needs your attention" : `${sayCount(waiting)} items need your attention` };
}

/** myWorkBadge counts the reader's work that is overdue or due today (#3261). */
export function myWorkBadge(due: number): NavBadge {
  return { count: due, label: `${sayCount(due)} overdue or due today` };
}

/** insightsBadge counts what people and assistants found that waits for a review. */
function insightsBadge(waiting: number): NavBadge {
  return { count: waiting, label: waiting === 1 ? "1 insight to review" : `${sayCount(waiting)} insights to review` };
}

/**
 * useNavBadges counts the work waiting on the reader in the sections that
 * accumulate any, keyed by nav path. myWork is whether the reader has My work:
 * a person of an external persona does not, and is not asked for its count.
 *
 * The portal sends no push notifications, so the bar is where someone finds
 * out that something needs them, a request to decide, a thread to answer or
 * an insight to review, without opening the page (#617, #2907).
 */
export function useNavBadges(myWork = false): Record<string, NavBadge> {
  // The one count the Inbox's Waiting for you tab and Home show (#2907).
  const waiting = useWaiting().data?.total ?? 0;

  // Only somebody who reviews is answered how many insights wait (#3339).
  const knowledge = useWaitingInsights(useReviews());

  // The work assigned to the reader that is overdue or due today (#3261).
  const due = useMyWorkCount(myWork).data?.due ?? 0;

  return {
    "/feedback": inboxBadge(waiting),
    "/my-work": myWorkBadge(myWork ? due : 0),
    "/knowledge": insightsBadge(knowledge),
  };
}
