import { useQuery, useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { basedOn, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { apiFetch } from "../client";
import { refreshWaiting } from "./waiting";
import {
  useOffsetInfiniteQuery,
  paginatedFetch,
  type InfiniteResult,
} from "./infinite";
import type { PaginatedResponse, Thread, ThreadUpdateResult, ThreadVisibility, ThreadWithMeta, ThreadEvent, ThreadKind, ThreadStatus, ThreadTargetType, ThreadEventType, ThreadAnchor, ThreadChain, SignoffSummary } from "../types";

// THREAD_PAGE_SIZE matches the server-side default thread window and stays under
// the API max (200), so the feedback lists load incrementally rather than
// capping at a single page (#972).
export const THREAD_PAGE_SIZE = 50;

const threadKey = (t: ThreadWithMeta): string => t.id;

// --- Feedback threads (#601) ---

export interface ThreadListFilter {
  target_type?: ThreadTargetType;
  asset_id?: string;
  collection_id?: string;
  prompt_id?: string;
  knowledge_page_id?: string;
  project_id?: string;
  kind?: ThreadKind;
  status?: ThreadStatus;
  limit?: number;
  offset?: number;
}

function threadQuery(filter: ThreadListFilter): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(filter)) {
    if (v !== undefined && v !== null && v !== "") sp.set(k, String(v));
  }
  const qs = sp.toString();
  return qs ? `?${qs}` : "";
}

// A list filter is "scoped" once it targets a single object or the standalone
// channel; until then the query is disabled (the backend requires a scope).
function threadFilterScoped(filter: ThreadListFilter): boolean {
  return (
    filter.target_type === "standalone" ||
    !!filter.asset_id ||
    !!filter.collection_id ||
    !!filter.prompt_id ||
    !!filter.knowledge_page_id
  );
}

export function useThreads(filter: ThreadListFilter) {
  return useQuery({
    queryKey: ["threads", filter],
    queryFn: () =>
      apiFetch<PaginatedResponse<ThreadWithMeta>>(`/threads${threadQuery(filter)}`),
    enabled: threadFilterScoped(filter),
  });
}

// useInfiniteThreads is the paginated counterpart of useThreads: it accumulates
// pages so a scope with more than one page of threads (e.g. the standalone
// General channel) can load them all. Like useThreads it stays disabled until
// the filter targets a scope the backend accepts.
export function useInfiniteThreads(filter: ThreadListFilter): InfiniteResult<ThreadWithMeta> {
  return useOffsetInfiniteQuery<ThreadWithMeta>({
    queryKey: ["threads", "infinite", filter],
    pageSize: THREAD_PAGE_SIZE,
    keyOf: threadKey,
    enabled: threadFilterScoped(filter),
    fetchPage: (offset, limit) =>
      paginatedFetch<ThreadWithMeta>("/threads", offset, limit, {
        target_type: filter.target_type,
        asset_id: filter.asset_id,
        collection_id: filter.collection_id,
        prompt_id: filter.prompt_id,
        knowledge_page_id: filter.knowledge_page_id,
        kind: filter.kind,
        status: filter.status,
      }),
  });
}

export function useThread(id: string) {
  return useQuery({
    queryKey: ["thread", id],
    queryFn: () => apiFetch<Thread>(`/threads/${id}`),
    enabled: !!id,
  });
}

export function useThreadEvents(id: string) {
  return useQuery({
    queryKey: ["thread-events", id],
    queryFn: () =>
      apiFetch<{ data: ThreadEvent[] }>(`/threads/${id}/events`).then((r) => r.data),
    enabled: !!id,
  });
}

// useSignoff fetches "signed off by N of M" for an asset or collection (#603).
export function useSignoff(targetType: "assets" | "collections", id: string, enabled = true) {
  return useQuery({
    queryKey: ["signoff", targetType, id],
    queryFn: () => apiFetch<SignoffSummary>(`/${targetType}/${id}/signoff`),
    enabled: !!id && enabled,
  });
}

// useRespondValidation lets the feedback author mark a thread validated/disputed
// (#603). Disputing re-opens the thread server-side.
export function useRespondValidation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      threadId,
      result,
      reason,
    }: {
      threadId: string;
      result: "validated" | "disputed";
      reason?: string;
    }) =>
      apiFetch<Thread>(`/threads/${threadId}/validation`, {
        method: "POST",
        body: JSON.stringify({ result, reason }),
      }),
    onSuccess: () => refreshThreads(qc),
  });
}

/**
 * useRequestValidation asks a thread's author to confirm its resolution
 * (#2908). The server refuses the author themself, and asking someone who can
 * no longer open what the thread is about.
 */
export function useRequestValidation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (threadId: string) =>
      apiFetch<Thread>(`/threads/${threadId}/validation-request`, { method: "POST" }),
    onSuccess: () => refreshThreads(qc),
  });
}

// useThreadChain fetches the resolved thread -> insight -> changeset chain
// (#602). Only enabled once a thread has been linked to an insight; an
// unlinked thread has nothing to show and we avoid the round-trip.
export function useThreadChain(id: string, hasInsight: boolean) {
  return useQuery({
    queryKey: ["thread-chain", id],
    queryFn: () => apiFetch<ThreadChain>(`/threads/${id}/chain`),
    enabled: !!id && hasInsight,
  });
}

export interface CreateThreadInput {
  /** Internal (the default) or shared (#2227). */
  visibility?: ThreadVisibility;
  kind: ThreadKind;
  target_type: ThreadTargetType;
  asset_id?: string;
  collection_id?: string;
  prompt_id?: string;
  knowledge_page_id?: string;
  project_id?: string;
  anchor?: ThreadAnchor;
  target_version?: number;
  title?: string;
  requires_resolution?: boolean;
  body: string;
  /** How the text is read. The server's own choice when it is left out. */
  format?: "markdown" | "plain";
  /** References to the files that go with it. */
  attachments?: string[];
  rating?: number;
}

/** Refreshes everything that shows a thread: lists, one thread, its messages and the numbers. */
export function refreshThreads(qc: ReturnType<typeof useQueryClient>) {
  void qc.invalidateQueries({ queryKey: ["conversations"] });
  void qc.invalidateQueries({ queryKey: ["threads"] });
  void qc.invalidateQueries({ queryKey: ["thread"] });
  void qc.invalidateQueries({ queryKey: ["thread-events"] });
  void qc.invalidateQueries({ queryKey: ["thread-counts"] });
  // The activity feed and worklists (#617) are cross-artifact thread views, so a
  // create/reply/status change must refresh them too, not just the scoped lists.
  void qc.invalidateQueries({ queryKey: ["feedback"] });
  void qc.invalidateQueries({ queryKey: ["worklist"] });
  // A reply, a status change or a validation answer can leave Waiting for you
  // (#2907).
  refreshWaiting(qc);
}

export function useCreateThread() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateThreadInput) =>
      apiFetch<Thread>(`/threads`, {
        method: "POST",
        body: JSON.stringify(input),
      }),
    onSuccess: () => refreshThreads(qc),
  });
}

// Capturing a feedback thread as a reviewable insight (#662). The optional
// fields override the defaults (content derived from the thread, sink class
// business_knowledge). Requires apply_knowledge access server-side.
export interface CaptureThreadInsightInput {
  threadId: string;
  content?: string;
  category?: string;
  confidence?: string;
  sink_class?: string;
  entity_urns?: string[];
}

export interface CaptureThreadInsightResult {
  insight_id: string;
  status: string;
  linked: boolean;
}

export function useCaptureThreadInsight() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ threadId, ...body }: CaptureThreadInsightInput) =>
      apiFetch<CaptureThreadInsightResult>(`/threads/${threadId}/insight`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      refreshThreads(qc);
      // A new pending insight enters the review queue and its stats.
      void qc.invalidateQueries({ queryKey: ["insights"] });
      void qc.invalidateQueries({ queryKey: ["insight-stats"] });
    },
  });
}

export interface AppendThreadEventInput {
  threadId: string;
  event_type?: ThreadEventType;
  body?: string;
  format?: "markdown" | "plain";
  attachments?: string[];
  rating?: number;
  parent_event_id?: string;
  /** The newest event the reader has seen: refused when somebody else wrote since. */
  after?: string;
}

export function useAppendThreadEvent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ threadId, ...body }: AppendThreadEventInput) =>
      apiFetch<ThreadEvent>(`/threads/${threadId}/events`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    // Refused too: somebody may have written first, and that is to be read.
    onSettled: () => refreshThreads(qc),
  });
}

export interface UpdateThreadInput {
  id: string;
  status?: ThreadStatus;
  requires_resolution?: boolean;
  /** Internal or shared (#2227); a moderator's change is recorded on the timeline. */
  visibility?: ThreadVisibility;
  // validation_state is intentionally not settable via the generic update:
  // validation transitions go through useRespondValidation (#603).
}

export function useUpdateThread() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: UpdateThreadInput) =>
      apiFetch<ThreadUpdateResult>(`/threads/${id}`, {
        method: "PATCH",
        body: JSON.stringify(body),
      }),
    onSuccess: () => refreshThreads(qc),
  });
}

/**
 * useUndoStatusChange takes back a status change (#2532): the status it
 * replaced is restored and its line removed. The server allows it to the
 * person who made the change, for STATUS_UNDO_MS, until someone else adds to
 * the thread.
 */
export function useUndoStatusChange() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ threadId, eventId }: { threadId: string; eventId: string }) =>
      apiFetch<{ thread_id: string; status: string }>(`/threads/${threadId}/events/${eventId}/undo`, {
        method: "POST",
      }),
    onSuccess: () => refreshThreads(qc),
  });
}

/** STATUS_UNDO_MS is how long after a status change its author may undo it. */
export const STATUS_UNDO_MS = 10 * 60 * 1000;

// useEditThreadEvent replaces the text of a message the signed-in person
// wrote (#2514). The server refuses anyone but the author.
export function useEditThreadEvent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ threadId, eventId, version, ...change }: { threadId: string; eventId: string; version?: string; body: string; attachments?: string[] }) =>
      apiFetch<ThreadEvent>(`/threads/${threadId}/events/${eventId}`, { method: "PATCH", headers: basedOn(version), body: JSON.stringify(change) }),
    // A refused change is because the text is another one now.
    onSettled: () => refreshThreads(qc),
  });
}

export interface DeleteThreadEventResult {
  event_id: string;
  deleted: boolean;
  /** It was the only message, so the conversation went with it. */
  thread_deleted: boolean;
  undo?: UndoTicket;
}

/** What was deleted can be brought back for ten minutes. */
function deleted(qc: QueryClient, what: "Conversation" | "Comment", undo: UndoTicket | undefined) {
  refreshThreads(qc);
  toastWithUndo(`${what} deleted`, undo && (() => undoChange(undo)), () => refreshThreads(qc), `${what} restored`);
}

// useDeleteThreadEvent deletes a message (#2514): its author's, or any on a
// target the person owns or edits. The server decides.
export function useDeleteThreadEvent(whole: "Conversation" | "Comment" = "Conversation") {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ threadId, eventId }: { threadId: string; eventId: string }) =>
      apiFetch<DeleteThreadEventResult>(`/threads/${threadId}/events/${eventId}`, {
        method: "DELETE",
      }),
    onSuccess: (res) => deleted(qc, res.thread_deleted ? whole : "Comment", res.undo),
  });
}

export function useDeleteThread() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiFetch<{ status: string; undo?: UndoTicket }>(`/threads/${id}`, { method: "DELETE" }),
    onSuccess: ({ undo }) => deleted(qc, "Conversation", undo),
  });
}
