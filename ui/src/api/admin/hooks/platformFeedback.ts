import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toastWithUndo, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { listQuery, useServerList, type ListPlace } from "@/api/list";
import type { WorkItem, WorkView } from "@/api/portal/hooks/work";
import { apiFetch as portalFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";

// Platform feedback (#3498 to #3501): what AI agents report that they could
// not do here, what they propose, and how often they are asked to report.

export type PostKind = "blocked" | "improvement";
export type PostStatus = "open" | "planned" | "done" | "declined";
export type BenefitKind = "possible" | "fewer_steps" | "fewer_calls" | "fewer_tokens";

export interface Post {
  id: string;
  kind: PostKind;
  /** Of a blocked one. */
  trying_to: string;
  blocked_by: string;
  suggestion: string;
  /** Of an improvement. */
  observed?: string;
  proposal?: string;
  benefit?: string;
  benefit_kind?: BenefitKind | "";
  tool: string;
  status: PostStatus;
  status_release?: string;
  status_reason?: string;
  status_changed_by?: string;
  status_changed_at?: string;
  report_count: number;
  personas: number;
  sessions: number;
  created_at: string;
  last_reported_at: string;
  persona_names: string[];
  /** The worst that became of its messages. */
  delivery: "failed" | "waiting" | "sent" | "none";
  /** The work item that was made from it. */
  task?: string;
}

/** What became of the message about a post. */
export interface Told {
  channel?: string;
  person?: string;
  /** Missing where the channel was deleted. */
  kind?: string;
  /** inbox: a person who sees it in the portal only. */
  status: "failed" | "waiting" | "sent" | "inbox";
  tries: number;
  error?: string;
  at: string;
  can_resend?: boolean;
}

export interface PostPage extends Post {
  channels: Told[];
  people: Told[];
  /** The settings name a channel now. */
  has_channels: boolean;
  place: ListPlace;
}

export interface PostReport {
  persona: string;
  /** "Unknown" when none was recorded. */
  persona_title: string;
  calls: string[] | null;
  reported_at: string;
}

type ByKind = Record<PostKind, number>;

/** What stands above the lists. */
export interface FeedbackWeek {
  enabled: boolean;
  /** False where the server has no database to keep the posts in. */
  recorded: boolean;
  open: ByKind;
  undelivered: ByKind;
  reports: ByKind;
  asked: number;
  not_accepted: number;
  reasons: { reason: string; name: string; count: number }[];
}

export interface Asked {
  id: string;
  /** Empty for a call without a known persona. Several are joined by a plus sign. */
  persona: string;
  title: string;
  refusal: number;
  missing: number;
  gate: number;
  pattern: number;
  all: number;
  reports: number;
  /** Missing where nobody was asked. */
  per_100?: number;
}

interface AskedAnswer {
  days: number;
  sums: { asked: number; reports: number };
  /** Missing where the record does not reach back that far. */
  before?: { asked: number; reports: number };
}

export interface Release {
  version: string;
  current?: boolean;
  since?: string;
}

const FEEDBACK = ["platform-feedback"] as const;
const PATH = "/platform-feedback";
const at = (id: string) => `${PATH}/${encodeURIComponent(id)}`;

export const useWeek = () => useQuery({ queryKey: [...FEEDBACK, "week"], queryFn: () => apiFetch<FeedbackWeek>(`${PATH}/week`) });

/** The state asks for one kind always: the numbers beside the filters follow it. */
export const usePosts = (state: ListState) => useServerList<Post>({ queryKey: FEEDBACK, path: `${PATH}/posts/list`, state, admin: true });

export const useAsked = (days: number, state: ListState) =>
  useServerList<Asked, AskedAnswer>({ queryKey: FEEDBACK, path: `${PATH}/asked/list?days=${days}`, state, admin: true, rows: { in: "items", id: (r: Asked) => r.persona || "unknown" } });

const SOON = 10_000;

/** One post, with its place in the list that `state` describes. */
export const usePost = (id: string, state: ListState) =>
  useQuery({
    queryKey: [...FEEDBACK, "post", id, listQuery({ ...state, page: 1 })],
    queryFn: () => {
      const query = listQuery({ ...state, page: 1 });
      return apiFetch<PostPage>(`${at(id)}/page${query && `?${query}`}`);
    },
    refetchInterval: ({ state: { data } }) => (data?.channels.some((c) => c.status === "waiting") ? SOON : false),
  });

const REPORTS = 20;
export const usePostReports = (id: string) =>
  useInfiniteQuery({
    queryKey: [...FEEDBACK, "reports", id],
    queryFn: ({ pageParam }) => apiFetch<{ items: PostReport[]; total: number; page: number; per_page: number }>(`${at(id)}/reports?page=${pageParam}&per_page=${REPORTS}`),
    initialPageParam: 1,
    getNextPageParam: ({ page, per_page, total }) => (page * per_page < total ? page + 1 : undefined),
    placeholderData: keepPreviousData,
  });

export const useReleases = () => useQuery({ queryKey: [...FEEDBACK, "releases"], queryFn: () => apiFetch<Release[]>(`${PATH}/releases`) });

export interface Mark {
  action: PostStatus;
  ids: string[];
  args?: { release?: string; reason?: string };
}

const useRefresh = () => {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: FEEDBACK });
};

/** Gives posts another status. */
export function useMark() {
  const refresh = useRefresh();
  const change = useMutation({
    mutationFn: ({ action, ids, args = {} }: Mark) => apiFetch<BulkResult & { posts: Post[]; undo?: UndoTicket }>(`${PATH}/posts/bulk`, { method: "POST", body: JSON.stringify({ action, ids, args }) }),
    onSuccess: () => refresh(),
  });
  return { ...change, refresh };
}

/** Sends the message about a post to a channel again. */
export function useResend(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (channel: string) => apiFetch(`${at(id)}/resend`, { method: "POST", body: JSON.stringify({ channel }) }),
    onSuccess: () => refresh(),
  });
}

/** The work item that was made from a post. 404 where the reader cannot open its project. */
export const useTask = (task: string | undefined) =>
  useQuery({ queryKey: [...FEEDBACK, "task", task], queryFn: () => portalFetch<WorkView>(`/work/${encodeURIComponent(task!)}`), enabled: Boolean(task) });

const keepTask = (id: string, task: string) => apiFetch<Post>(`${at(id)}/task`, { method: "PUT", body: JSON.stringify({ task }) });

/** Forgets which work item was made from a post. The work item stays. */
export function useForgetTask(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: () => keepTask(id, ""),
    onSuccess: () => refresh(),
  });
}

/**
 * Makes a work item of a post, in two steps: the work item, then that the post
 * knows it. A second try after the first step makes no second work item.
 */
export function useMakeTask(id: string) {
  const qc = useQueryClient();
  const refresh = useRefresh();
  const made = useMutation({
    mutationFn: ({ project, ...body }: { project: string; title: string; text: string }) =>
      portalFetch<WorkItem & { undo?: UndoTicket }>(`/projects/${encodeURIComponent(project)}/work`, { method: "POST", body: JSON.stringify(body) }),
    onSettled: () => qc.invalidateQueries({ queryKey: ["work"] }),
  });
  const kept = useMutation({ mutationFn: (item: string) => keepTask(id, item), onSuccess: () => refresh() });
  const takeBack = async (item: WorkItem & { undo?: UndoTicket }) => {
    await keepTask(id, "");
    await (item.undo ? undoChange(item.undo) : portalFetch(`/projects/${encodeURIComponent(item.project)}/work-archive`, { method: "POST", body: JSON.stringify({ refs: [item.id] }) }));
  };
  return {
    busy: made.isPending || kept.isPending,
    /** The work item exists, and the post does not know it yet. */
    item: made.data,
    error: made.error ?? kept.error,
    run: async (input: { project: string; title: string; text: string }) => {
      const item = made.data ?? (await made.mutateAsync(input));
      await kept.mutateAsync(item.id);
      toastWithUndo(`${item.reference} was created in ${item.project_name}`, () => takeBack(item), () => {
        void refresh();
        void qc.invalidateQueries({ queryKey: ["work"] });
      }, "The work item was taken back");
    },
  };
}
