import { useEffect } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { useStream } from "@/api/stream";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { StatusTold, Thread, ThreadEvent, ThreadKind, ThreadStatus, ThreadTargetType } from "../types";
import { refreshThreads } from "./threads";
import { refreshWaiting } from "./waiting";

// The conversations of the Inbox (#3306 to #3308): the lists, one conversation,
// and everything that can be done in it.

/** The most characters a message can have. */
export const MESSAGE_MOST = 20_000;

export interface ConversationAbout {
  type: ThreadTargetType;
  id?: string;
  name?: string;
  /** It was deleted. The conversation can be read, and not answered. */
  gone?: boolean;
}

/** One conversation as a row says it. */
export interface Conversation {
  id: string;
  kind: ThreadKind;
  status: ThreadStatus;
  must_close: boolean;
  about: ConversationAbout;
  author_email: string;
  /** The start of the first message. */
  excerpt?: string;
  rating?: number;
  answers: number;
  created_at: string;
  last_at: string;
  /** Somebody else wrote since the reader last opened it. */
  new: boolean;
}

/** What a row of "Waiting for you" says of its conversation without opening it. */
export interface WaitingConversation extends Conversation {
  /** The whole message the row is about. */
  said?: string;
  /** The newest event, which an answer says it has seen. */
  newest?: string;
  reply?: { by: string; at: string; said?: string };
  /** Who says it is fixed. */
  asked?: { by: string; at: string };
  sign_off?: { approved: number; people: number; missing: string[] };
}

export interface FullConversation extends Conversation {
  events: ThreadEvent[];
}

const CONVERSATIONS = ["conversations"] as const;
const at = (id: string) => `/threads/${encodeURIComponent(id)}`;
const send = <T>(path: string, method: string, body?: object) => apiFetch<T>(path, { method, body: body && JSON.stringify(body) });

export const useRecent = (state: ListState) => useStream<Conversation>({ queryKey: CONVERSATIONS, path: "/threads/list", state });
export const useGeneral = (state: ListState) => useStream<Conversation>({ queryKey: CONVERSATIONS, path: "/threads/general", state });
/** Whether anybody is told of a general post. */
export const useReachesSomeone = () => useQuery({ queryKey: [...CONVERSATIONS, "reaches"], queryFn: () => apiFetch<{ reaches_someone: boolean }>("/feedback/general").then((r) => r.reaches_someone) });

export const useConversation = (id: string) => useQuery({ queryKey: [...CONVERSATIONS, "one", id], queryFn: () => apiFetch<FullConversation>(`${at(id)}/conversation`), retry: false });
/** What the reader may do in it. */
export const useMayIn = (id: string) => useQuery({ queryKey: [...CONVERSATIONS, "may", id], queryFn: () => apiFetch<Thread>(at(id)), retry: false });

/** Everything that shows a conversation is read again. */
export function useConversationsChanged() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: CONVERSATIONS });
    void qc.invalidateQueries({ queryKey: ["my-notifications"] });
    refreshThreads(qc);
  };
}

/** Marks it read once it is open, and again when something new came in. */
export function useReadIt(conversation: FullConversation | undefined) {
  const qc = useQueryClient();
  const [id, newest] = [conversation?.id, conversation?.events[conversation.events.length - 1]?.id];
  useEffect(() => {
    if (!id) return;
    send(`${at(id)}/read`, "POST").then(() => {
      void qc.invalidateQueries({ queryKey: [...CONVERSATIONS, "/threads/list"] });
      void qc.invalidateQueries({ queryKey: [...CONVERSATIONS, "/threads/general"] });
      void qc.invalidateQueries({ queryKey: ["my-notifications"] });
      refreshWaiting(qc);
    }).catch(() => undefined);
  }, [id, newest, qc]);
}

type Changed = Thread & { undo?: UndoTicket; status_notice?: StatusTold };

// Each says the newest event the reader has seen, `after`. When somebody else
// wrote since, nothing is saved, and overtakenBy says what they wrote.
export const answerConversation = (id: string, body: string, after?: string) => send<ThreadEvent>(`${at(id)}/events`, "POST", { event_type: "comment", body, format: "markdown", after });
export const setConversationStatus = (id: string, status: ThreadStatus, after?: string) => send<Changed>(at(id), "PATCH", { status, after });
export const askWhetherFixed = (id: string, after?: string) => send<Changed>(`${at(id)}/validation-request${after ? `?after=${encodeURIComponent(after)}` : ""}`, "POST");
export const sayWhetherFixed = (id: string, result: "validated" | "disputed", reason?: string) => send<Changed>(`${at(id)}/validation`, "POST", { result, reason });
export const editMessage = (id: string, event: string, body: string) => send<ThreadEvent>(`${at(id)}/events/${encodeURIComponent(event)}`, "PATCH", { body });
export const deleteMessage = (id: string, event: string) => send<{ thread_deleted: boolean; undo?: UndoTicket }>(`${at(id)}/events/${encodeURIComponent(event)}`, "DELETE");
export const deleteConversation = (id: string) => send<{ undo?: UndoTicket }>(at(id), "DELETE");

export interface Overtaken {
  by: string;
  at: string;
  /** What they wrote, empty when they did something else. */
  said?: string;
  newest: string;
}

/** What somebody else did first, when that is why a change was refused. */
export function overtakenBy(error: unknown): Overtaken | null {
  const body = (error as { body?: { event?: ThreadEvent; newest?: string } } | null)?.body;
  if (!body?.event || !body.newest) return null;
  return { by: body.event.author_email, at: body.event.created_at, said: body.event.body ?? "", newest: body.newest };
}

export interface NewPost {
  kind: ThreadKind;
  body: string;
  requires_resolution: boolean;
}

/** Writes a general post. */
export function usePost() {
  const changed = useConversationsChanged();
  return useMutation({ mutationFn: (post: NewPost) => send<Thread>("/threads", "POST", { ...post, target_type: "standalone" }), onSuccess: changed });
}

const LONG_ENOUGH = 12;
/** What is compared of a post: how it begins. */
const COMPARED = 2_000;

/** Posts that may say the same already, once there is enough to compare. */
export function useAlike(text: string) {
  const words = text.trim().slice(0, COMPARED);
  return useQuery({
    queryKey: [...CONVERSATIONS, "alike", words],
    queryFn: () => apiFetch<{ items: Conversation[] }>(`/threads/general/alike?text=${encodeURIComponent(words)}`).then((r) => r.items),
    enabled: words.length >= LONG_ENOUGH,
    retry: false,
  });
}
