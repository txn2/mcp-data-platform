import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { listQuery, useServerList, type ListPlace, type ServerList } from "@/api/list";
import { apiFetch as adminFetch, ApiError as AdminError } from "@/api/admin/client";
import type { CallRecord } from "@/api/admin/types/calls";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { ApiError, apiFetch } from "../client";

// Calls (#3313, #3314): each query and request that was recorded, the reader's
// own or everyone's, and whether other people should find it.

/** never: the catalog cannot list its kind. Left out: nothing was made from it yet. */
export type CallReview = "waiting" | "published" | "declined" | "never";

export interface CallRow extends CallRecord {
  review?: CallReview;
}

/** The operation a request called, as the API catalog describes it. */
export interface AskedOperation {
  operation_id: string;
  /** The part of the description it is in. */
  spec?: string;
  method: string;
  path: string;
  summary?: string;
}

/** What a request sent, without its credentials. */
export interface SentValues {
  path_params?: Record<string, string>;
  query_params?: Record<string, unknown>;
  headers?: Record<string, unknown>;
  body?: unknown;
}

/** What goes with a decision: the reason of a decline, and whether what was sent is published too. */
export interface ReviewGiven {
  note?: string;
  with_values?: boolean;
}

export interface CallPage extends CallRow {
  /** Left out when it sent nothing, or when that is not kept. */
  values?: SentValues;
  /** The reader may undo what was decided about it. */
  can_take_back: boolean;
  /** The name of its tool. */
  tool_title: string;
  /** After how many days a call is deleted when nothing came of it. */
  retention_days: number;
  /** Left out when nothing describes it, or when the reader may not use it. */
  asked?: AskedOperation;
  session_title?: string;
  /** The tables it read that the catalog has. */
  reads?: string[];
  blocked?: "no_catalog" | "not_described" | "reads_nothing" | "not_in_catalog" | "not_kept";
  /** Where it stands among the calls that wait. Position 0: it does not. */
  queue: ListPlace;
}

export type ReviewAct = "promote" | "reject" | "unpublish" | "put-back";

const keyOf = (all: boolean) => ["activity", all ? "everyone" : "own", "calls"] as const;
const PATH = "/calls/list";
const fetchFor = (all: boolean) => (all ? adminFetch : apiFetch);

export const useCallList = (all: boolean, state: ListState) =>
  useServerList<CallRow, { retention_days: number }>({ queryKey: keyOf(all), path: PATH, admin: all, state, people: ["person"], grows: true });

/** How many of the reader's calls the list holds for a time, by tool. */
export function useCallCounts(at: string) {
  const query = listQuery({ ...EMPTY_LIST, filters: { at: [at] } }, 1);
  return useQuery({ queryKey: [...keyOf(false), "counts", query], queryFn: () => apiFetch<ServerList<CallRow>>(`${PATH}?${query}`) });
}

export const useCall = (all: boolean, id: string, enabled = true) =>
  useQuery({ queryKey: [...keyOf(all), "one", id], queryFn: () => fetchFor(all)<CallPage>(`/calls/${encodeURIComponent(id)}/page`), enabled });

/** Publishes or declines a call, or takes either back. What waits is counted again after it. */
export function useReviewCall(all: boolean) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, act, given }: { id: string; act: ReviewAct; given?: ReviewGiven }) =>
      fetchFor(all)<CallRecord>(`/calls/${encodeURIComponent(id)}/${act}`, { method: "POST", body: given && JSON.stringify(given) }),
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: keyOf(true) }), qc.invalidateQueries({ queryKey: keyOf(false) })]),
  });
}

export interface FirstReview {
  review: "published" | "declined";
  by: string;
}

/** Another person's decision, when it came before the reader's. */
export function reviewedBefore(error: unknown): FirstReview | undefined {
  if (!(error instanceof ApiError || error instanceof AdminError) || error.status !== 409) return undefined;
  const { review, decided_by = "" } = (error.body ?? {}) as { review?: FirstReview["review"]; decided_by?: string };
  return review && { review, by: decided_by };
}
