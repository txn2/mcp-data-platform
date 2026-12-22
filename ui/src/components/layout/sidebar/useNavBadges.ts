import { useWaiting } from "@/api/portal/hooks";
import { useInsightStats } from "@/api/admin/hooks";
import { useMyWorkCount } from "@/api/portal/hooks/work";

/** What a nav item says about work waiting in its section. */
export interface NavBadge {
  count: number;
  /** Names the count where only a dot fits, e.g. on a collapsed rail. */
  label: string;
}

/** inboxBadge counts what is waiting on the reader (#2907). */
export function inboxBadge(waiting: number): NavBadge {
  return { count: waiting, label: waiting === 1 ? "1 thing needs you" : `${waiting} things need you` };
}

/** myWorkBadge counts the reader's work that is late or due today (#3261). */
export function myWorkBadge(due: number): NavBadge {
  return { count: due, label: `${due} late or due today` };
}

/**
 * useNavBadges counts the work waiting on the reader in the sections that
 * accumulate any, keyed by nav path. myWork is whether the reader has My work:
 * a person of an external persona does not, and is not asked for its count.
 *
 * The portal sends no push notifications, so the rail is where someone finds
 * out that something needs them, a request to decide, a thread to answer or
 * an insight to review, without opening the page (#617, #2907).
 */
export function useNavBadges(isAdmin: boolean, myWork = false): Record<string, NavBadge> {
  // The one count the Inbox's Waiting on you tab and Home show (#2907).
  const waiting = useWaiting().data?.total ?? 0;

  // The team-wide pending count is admin-scoped, so the fetch is gated on
  // isAdmin to avoid a 401 poll for a non-admin reviewer (see #662).
  const insightStats = useInsightStats({ enabled: isAdmin });
  const knowledge = isAdmin ? (insightStats.data?.total_pending ?? 0) : 0;

  // The work assigned to the reader that is late or due today (#3261).
  const due = useMyWorkCount(myWork).data?.due ?? 0;

  return {
    "/feedback": inboxBadge(waiting),
    "/my-work": myWorkBadge(myWork ? due : 0),
    "/knowledge": {
      count: knowledge,
      label: `${knowledge} insights awaiting review`,
    },
  };
}
