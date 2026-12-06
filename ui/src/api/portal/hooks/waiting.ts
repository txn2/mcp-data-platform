import { useQuery, type QueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// Waiting on you (#2907): one list of everything that needs the signed-in
// person to act, newest first, and the one count the rail badge, the Inbox
// tab and Home show. Each entry carries its source's own record, which the
// actions taken in place read.

export type WaitingKind = "approval" | "access_request" | "feedback" | "mention" | "validation" | "insight";

export interface WaitingAbout {
  type: string;
  id: string;
  title?: string;
}

export interface WaitingEntry {
  kind: WaitingKind;
  id: string;
  title: string;
  asked_by?: string;
  about?: WaitingAbout;
  since: string;
  /** The portal path where the entry lives. */
  link: string;
  record: unknown;
}

export interface WaitingResult {
  data: WaitingEntry[];
  total: number;
  /** The kinds that could not be read this time. */
  unavailable: WaitingKind[];
  limit: number;
  offset: number;
}

export const waitingKey = ["waiting"] as const;

/** useWaiting reads the list; the count refreshes each minute, as the unread count does. */
export function useWaiting(limit = 50) {
  return useQuery({
    queryKey: [...waitingKey, limit],
    queryFn: () => apiFetch<WaitingResult>(`/waiting?limit=${limit}`),
    refetchInterval: 60_000,
  });
}

/** refreshWaiting re-reads the list after anything that can add or remove an entry. */
export function refreshWaiting(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: waitingKey });
}
