import { keepPreviousData, useQuery, type QueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { WaitingConversation } from "./conversations";

// Waiting for you (#2907, #3306): one list of everything that needs the
// signed-in person to act, newest first, and the one count the rail, the Inbox
// tab and Home show. Each entry carries its source's own record, which the
// actions taken in place read.

export type WaitingKind = "approval" | "access_request" | "feedback" | "mention" | "validation";

/** Who something waits on, and why: people by name, or a queue any one of whose people may answer (#3600). */
export interface WaitsOn {
  people: string[];
  /** "taken" and "handed": it was a queue's, or somebody else's, until a person took it or gave it to them (#3710). */
  why: "named" | "asked" | "owner" | "queue" | "taken" | "handed";
  /** What an owner owns: site, application, automation, file, asset, collection or prompt. */
  owned?: string;
  /** "administrators", or the personas named, with a comma between two. */
  queue?: string;
  /** Who handed it over, and since when it is theirs. */
  by?: string;
  at?: string;
  /** It waited on them for longer than the setting allows: so many days. It is in the queue as well. */
  days?: number;
  /** When they were last reminded. */
  reminded_at?: string;
}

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
  /** Absent for a kind that is always the reader's own. */
  waits_on?: WaitsOn;
  /** The conversation it is about, unless conversations could not be read. */
  conversation?: WaitingConversation;
}

/** What waits on nobody in particular. No badge counts it. */
export interface WaitingQueue {
  name: string;
  total: number;
  data: WaitingEntry[];
}

export interface WaitingResult {
  data: WaitingEntry[];
  /** Everything that waits on the reader by name, whatever one kind is chosen, or what waits of several chosen kinds. */
  total: number;
  kinds?: Partial<Record<WaitingKind, number>>;
  queues?: WaitingQueue[];
  /** The kinds that could not be read this time. */
  unavailable: WaitingKind[];
  limit: number;
  offset: number;
}

export const waitingKey = ["waiting"] as const;

/**
 * The list of one kind, of several, or of all (""). With several, the numbers
 * are of those kinds alone. The count refreshes each minute, as the unread
 * count does.
 */
export function useWaiting(limit = 50, kind: WaitingKind | "" | WaitingKind[] = "", enabled = true) {
  const kinds = [kind].flat().filter(Boolean).map((k) => `&kind=${k}`).join("");
  return useQuery({
    queryKey: [...waitingKey, limit, kinds],
    queryFn: () => apiFetch<WaitingResult>(`/waiting?limit=${limit}${kinds}`),
    refetchInterval: 60_000,
    placeholderData: keepPreviousData,
    enabled,
  });
}

/** refreshWaiting re-reads the list after anything that can add or remove an entry. */
export function refreshWaiting(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: waitingKey });
}
