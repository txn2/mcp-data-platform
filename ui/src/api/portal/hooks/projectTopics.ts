import { useEffect } from "react";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { useStream } from "@/api/stream";
import type { ListState } from "@/lib/list";
import { useLiveItem } from "@/lib/live/items";
import { apiFetch } from "../client";
import type { ThreadEvent } from "../types";
import type { Written } from "./itemTalk";
import { headerKey, projectPath, sendOnly } from "./projectHeader";
import { refreshThreads } from "./threads";
import { refreshWaiting } from "./waiting";
import type { WorkState } from "./work";

// The Discussions of a project (#3597): its topics, one of them with its
// replies, and what can be done with it. A topic is a thread about the project,
// so its messages are changed, deleted and reacted to by the routes of threads.

/** The most characters the title of a topic has. */
export const TOPIC_TITLE_MAX = 200;
export const TOPIC_TAGS_MAX = 10;

/** Who said something, and when. */
export interface SaidBy {
  email: string;
  at: string;
  /** An assistant wrote it for them. */
  assistant?: boolean;
}

/** One topic as the list says it. */
export interface Topic {
  id: string;
  title: string;
  started: SaidBy;
  /** The start of the first message, without its formatting. */
  excerpt: string;
  tags: string[];
  pinned: boolean;
  /** Set once it is closed. It can be read then, and not answered. */
  closed?: SaidBy;
  answered: boolean;
  /** How many replies and files it has. */
  replies: number;
  files: number;
  /** The last reply. Left out where there is none. */
  last?: SaidBy;
  /** Something in it was written since the reader opened it last. */
  new: boolean;
}

/** A work item that was made from a topic. */
export interface TopicWork {
  reference: string;
  title: string;
  state: WorkState;
  /** The message it was made from. */
  event: string;
}

export interface TopicPage extends Topic {
  /** The first message, the replies, and when it was closed and opened again. */
  events: ThreadEvent[];
  /** The reply that answers it. */
  answer?: string;
  work: TopicWork[];
  /** What the reader may do: pin (Leads), change it or mark its answer (Leads and whoever started it). */
  can: { pin: boolean; change: boolean };
}

/** Which topics are shown. */
export type TopicShow = "open" | "new" | "mine" | "closed";

export interface TagCount {
  value: string;
  count: number;
}

export interface NewTopic extends Written {
  title: string;
  tags: string[];
}

export type TopicChange = Partial<{ title: string; tags: string[]; pinned: boolean; closed: boolean; answer: string | null }>;

/** Every new topic, or only those the reader takes part in. */
export type TopicNews = "all" | "mine";
export interface TopicFollowing {
  news: TopicNews;
  /** How many people are told of a new topic, without the reader. */
  others: number;
}

// Under "threads", which every change of a message makes out of date.
const topicsKey = (project: string) => ["threads", "topics", project] as const;
const topicKey = (project: string, id: string) => [...topicsKey(project), "one", id] as const;
const followingKey = (project: string) => [...topicsKey(project), "following"] as const;

const topicsPath = (project: string) => `${projectPath(project)}/topics`;
const topicPath = (project: string, id: string) => `${topicsPath(project)}/${encodeURIComponent(id)}`;
const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) });

/** How often an open topic is asked for what others wrote. */
export const REREAD = 20_000;
const PER_PAGE = 50;

/** The topics of a project: those that are pinned, then the one with the newest message first. */
export const useTopics = (project: string, state: ListState) =>
  useStream<Topic>({ queryKey: [...topicsKey(project), "list"], path: `${topicsPath(project)}/list`, state, perPage: PER_PAGE });

/** Asking again changes nothing: the topic is not there, or not for this reader. */
export const isOver = (error: unknown) => [403, 404].includes((error as { status?: number } | null)?.status ?? 0);

/** A topic, read again while it is open. A read that fails is tried again the next time. */
export const useTopic = (project: string, id: string) =>
  useQuery({
    queryKey: topicKey(project, id),
    queryFn: () => apiFetch<TopicPage>(topicPath(project, id)),
    refetchInterval: (q) => (isOver(q.state.error) ? false : REREAD),
    retry: false,
  });

/** Reads the topics on the page again when the server says that something was said in one of the project (#3601). */
export function useLiveTopics(project: string) {
  const qc = useQueryClient();
  useLiveItem("project", project, () => {
    for (const shown of ["list", "one", "tags"]) void qc.invalidateQueries({ queryKey: [...topicsKey(project), shown] });
    void qc.invalidateQueries({ queryKey: headerKey(project) });
  });
}

/** The tags of the project's topics, the most used first. */
export const useTopicTags = (project: string) =>
  useQuery({ queryKey: [...topicsKey(project), "tags"], queryFn: () => apiFetch<{ tags: TagCount[] }>(`${topicsPath(project)}/tags`).then((r) => r.tags) });

/** Reads again what shows a topic: the list, its page, and the numbers at the top of the project. */
export function refreshTopics(qc: QueryClient, project: string) {
  refreshThreads(qc);
  void qc.invalidateQueries({ queryKey: headerKey(project) });
}

export function useStartTopic(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (topic: NewTopic) => apiFetch<Topic>(topicsPath(project), json("POST", { ...topic, format: "markdown" })),
    onSuccess: () => refreshTopics(qc, project),
  });
}

export function useReplyTo(project: string, id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (said: Written) => apiFetch<ThreadEvent>(`/threads/${encodeURIComponent(id)}/events`, json("POST", { event_type: "comment", format: "markdown", ...said })),
    onSuccess: () => refreshTopics(qc, project),
  });
}

/** Changes the topic itself. The answer has what takes it back. */
export function useChangeTopic(project: string, id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (change: TopicChange) => apiFetch<{ undo?: UndoTicket }>(topicPath(project, id), json("PATCH", change)),
    onSuccess: () => refreshTopics(qc, project),
  });
}

export function useDeleteTopic(project: string, id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<{ undo?: UndoTicket }>(topicPath(project, id), { method: "DELETE" }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: topicKey(project, id) });
      void qc.invalidateQueries({ queryKey: [...topicsKey(project), "list"] });
      void qc.invalidateQueries({ queryKey: headerKey(project) });
    },
  });
}

/** Keeps that a work item was made from a message of the topic. `onFail` is also called when what asked for it is gone from the page. */
export function useLinkWork(project: string, id: string, onFail: (error: Error, reference: string) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ reference, event }: { reference: string; event: string }) => sendOnly(`${topicPath(project, id)}/work/${encodeURIComponent(reference)}`, json("PUT", { event })),
    onSuccess: () => refreshTopics(qc, project),
    onError: (error, { reference }) => onFail(error, reference),
  });
}

/** Opening a topic reads it, also what arrives while it is open. */
export function useReadTopic(project: string, topic: Pick<TopicPage, "id" | "events"> | undefined) {
  const qc = useQueryClient();
  const [id, newest] = [topic?.id, topic?.events[topic.events.length - 1]?.id];
  useEffect(() => {
    if (!id) return;
    sendOnly(`/threads/${encodeURIComponent(id)}/read`, { method: "POST" }).then(() => {
      void qc.invalidateQueries({ queryKey: [...topicsKey(project), "list"] });
      void qc.invalidateQueries({ queryKey: headerKey(project) });
      refreshWaiting(qc);
    }).catch(() => undefined);
  }, [id, newest, project, qc]);
}

export const useTopicFollowing = (project: string) =>
  useQuery({ queryKey: followingKey(project), queryFn: () => apiFetch<TopicFollowing>(`${topicsPath(project)}/following`) });

export function useFollowTopics(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (news: TopicNews) => apiFetch<TopicFollowing>(`${topicsPath(project)}/following`, json("PUT", { news })),
    onSuccess: (now) => qc.setQueryData(followingKey(project), now),
  });
}
