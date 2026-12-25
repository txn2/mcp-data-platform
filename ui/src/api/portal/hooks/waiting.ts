import { keepPreviousData, useQuery, type QueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { WaitingConversation } from "./conversations";

// Waiting for you (#2907, #3306): one list of everything that needs the
// signed-in person to act, newest first, and the one count the rail, the Inbox
// tab and Home show. Each entry carries its source's own record, which the
// actions taken in place read.

export type WaitingKind = "approval" | "access_request" | "feedback" | "mention" | "validation" | "insight";

export interface WaitingAbout {
  type: string;
  id: string;
  title?: string;
}

export interface WaitingEntry<R = unknown> {
  kind: WaitingKind;
  id: string;
  title: string;
  asked_by?: string;
  about?: WaitingAbout;
  since: string;
  /** The portal path where the entry lives. */
  link: string;
  record: R;
  /** The conversation it is about, unless conversations could not be read. */
  conversation?: WaitingConversation;
}

export interface WaitingResult {
  data: WaitingEntry[];
  /** Everything that waits, whatever kind is chosen. */
  total: number;
  kinds?: Partial<Record<WaitingKind, number>>;
  /** The kinds that could not be read this time. */
  unavailable: WaitingKind[];
  limit: number;
  offset: number;
}

export const waitingKey = ["waiting"] as const;

/** The list of one kind, or of all. The count refreshes each minute, as the unread count does. */
export function useWaiting(limit = 50, kind: WaitingKind | "" = "") {
  return useQuery({
    queryKey: [...waitingKey, limit, kind],
    queryFn: () => apiFetch<WaitingResult>(`/waiting?limit=${limit}${kind && `&kind=${kind}`}`),
    refetchInterval: 60_000,
    placeholderData: keepPreviousData,
  });
}

/** refreshWaiting re-reads the list after anything that can add or remove an entry. */
export function refreshWaiting(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: waitingKey });
}
