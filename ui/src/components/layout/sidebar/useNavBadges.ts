import { useWaiting } from "@/api/portal/hooks";
import { useInsightStats } from "@/api/admin/hooks";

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

/**
 * useNavBadges counts the work waiting on the reader in the two sections that
 * accumulate any, keyed by nav path.
 *
 * The portal sends no push notifications, so the rail is where someone finds
 * out that something needs them, a request to decide, a thread to answer or
 * an insight to review, without opening the page (#617, #2907).
 */
export function useNavBadges(isAdmin: boolean): Record<string, NavBadge> {
  // The one count the Inbox's Waiting on you tab and Home show (#2907).
  const waiting = useWaiting().data?.total ?? 0;

  // The team-wide pending count is admin-scoped, so the fetch is gated on
  // isAdmin to avoid a 401 poll for a non-admin reviewer (see #662).
  const insightStats = useInsightStats({ enabled: isAdmin });
  const knowledge = isAdmin ? (insightStats.data?.total_pending ?? 0) : 0;

  return {
    "/feedback": inboxBadge(waiting),
    "/knowledge": {
      count: knowledge,
      label: `${knowledge} insights awaiting review`,
    },
  };
}
