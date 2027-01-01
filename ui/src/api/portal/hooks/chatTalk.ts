import { useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { comesLater, outbox, type Unsent } from "@/lib/chat/outbox";
import { beginsLate, hasEdge, threadWith, withChanges, withOne, withPage, type Talk } from "@/lib/chat/talk";
import { useLiveItem } from "@/lib/live/items";
import { useLive } from "@/lib/liveUpdates";
import type { Chat, ChatMessage, ChatPage, ChatReaction, ChatReplies, NewChatMessage } from "../chatTypes";
import { apiFetch } from "../client";
import type { ReactionKind } from "../types";
import { answersChanged } from "./chatAnswers";
import { aboutChanged, CHATS, chatPath, foundChanged, ONLY_WHILE_OPEN, REREAD, refreshChats } from "./chats";
import { sendOnly } from "./projectHeader";

// What is said in a chat (#3602): its messages a part at a time, its threads,
// what changes while it is open, and sending, changing and deleting.

const talkKey = (chat: string) => [...CHATS, "talk", chat] as const;
const threadsKey = (chat: string) => [...CHATS, "thread", chat] as const;
const threadKey = (chat: string, message: string) => [...threadsKey(chat), message] as const;

const messagePath = (chat: string, message: string, rest = "") => chatPath(chat, `/messages/${encodeURIComponent(message)}${rest}`);
const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) });

/** Which messages are asked for. Without a place: the latest. */
interface Place {
  before?: number;
  after?: number;
  around?: string;
}

const readPage = (chat: string, place: Place = {}) =>
  apiFetch<ChatPage>(chatPath(chat, `/messages?${new URLSearchParams(Object.entries(place).map(([k, v]) => [k, String(v)]))}`));

function patchTalk(qc: QueryClient, chat: string, change: (talk: Talk) => Talk) {
  qc.setQueryData<Talk>(talkKey(chat), (talk) => talk && change(talk));
}

function patchThreads(qc: QueryClient, chat: string, changed: ChatMessage[]) {
  qc.setQueriesData<ChatReplies>({ queryKey: threadsKey(chat) }, (thread) => thread && threadWith(thread, changed));
}

/** Shows one message as the server has it now, in the chat and in its thread. */
function putMessage(qc: QueryClient, m: ChatMessage) {
  patchTalk(qc, m.chat, (talk) => withOne(talk, m));
  patchThreads(qc, m.chat, [m]);
}

const MOST_READS = 3;

/** Reads a part of a chat, and again where something in the chat changed meanwhile, which the part may not have. */
async function steady<T>(qc: QueryClient, chat: string, read: () => Promise<T>): Promise<T> {
  const change = () => qc.getQueryData<Talk>(talkKey(chat))?.change;
  for (let i = 1; ; i++) {
    const was = change();
    const got = await read();
    if (i === MOST_READS || was === undefined || change() === was) return got;
  }
}

/** How long after each failure what changed is asked for again. */
const AGAIN_MS = [5_000, 15_000, 30_000];

/** Reads what changed since the page read last. One at a time: what comes meanwhile is asked for after it. */
function useCatchUp(chat: string) {
  const qc = useQueryClient();
  const state = useRef<{ busy: boolean; again: boolean; failures: number; timer?: ReturnType<typeof setTimeout> }>({ busy: false, again: false, failures: 0 });
  useEffect(() => () => clearTimeout(state.current.timer), [chat]);
  const read = async () => {
    const now = state.current;
    now.again = true;
    if (now.busy) return;
    now.busy = true;
    clearTimeout(now.timer);
    try {
      while (now.again) {
        now.again = false;
        const talk = qc.getQueryData<Talk>(talkKey(chat));
        if (!talk) return;
        const { messages, again } = await apiFetch<{ messages: ChatMessage[]; again: boolean }>(chatPath(chat, `/changes?since=${talk.change}`));
        if (again) {
          await qc.refetchQueries({ queryKey: talkKey(chat) });
          void qc.invalidateQueries({ queryKey: threadsKey(chat) });
        } else if (messages.length > 0) {
          patchTalk(qc, chat, (t) => withChanges(t, messages));
          patchThreads(qc, chat, messages);
          answersChanged(qc, chat, messages);
          aboutChanged(qc, chat);
        }
        now.failures = 0;
      }
    } catch (error) {
      // Nothing may be said about the chat again for long.
      if (comesLater(error)) now.timer = setTimeout(() => void read(), AGAIN_MS[Math.min(now.failures++, AGAIN_MS.length - 1)]);
    } finally {
      now.busy = false;
    }
  };
  return () => void read();
}

/** What a chat opens with: the part around a message, the first that is new, or the latest. */
async function firstPage(chat: string, read: number, around?: string): Promise<Talk> {
  // A message that is gone is not a reason to show nothing.
  const named = around && (await readPage(chat, { around }).catch(() => undefined));
  if (named) return named;
  const latest = await readPage(chat);
  return beginsLate(latest, read) ? { ...(await readPage(chat, { after: read })), after: read } : latest;
}

/**
 * The messages of a chat, kept up to date while the page is open. `at` is the
 * message that the address names.
 */
export function useTalk({ id: chat, read_seq }: Chat, at?: string) {
  const qc = useQueryClient();
  const live = useLive();
  const opens = useRef<{ around?: string; read: number }>({ around: at, read: read_seq });
  const read = useQuery({
    queryKey: talkKey(chat),
    queryFn: async () => {
      const page = await firstPage(chat, opens.current.read, opens.current.around);
      // The next time it is read anew it is for what is new.
      opens.current = { read: 0 };
      return page;
    },
    gcTime: ONLY_WHILE_OPEN,
    // What comes later joins it. It is never read anew for its age.
    staleTime: Infinity,
    refetchOnReconnect: false,
    retry: 1,
  });
  const catchUp = useCatchUp(chat);
  useLiveItem("chat", chat, catchUp);
  const run = useRef(catchUp);
  run.current = catchUp;
  const loaded = read.isSuccess;
  // What was said about it while it loaded found nothing to add to.
  useEffect(() => {
    if (loaded) run.current();
  }, [chat, loaded]);
  useEffect(() => {
    if (live !== "lost") return;
    const timer = setInterval(() => run.current(), REREAD);
    return () => clearInterval(timer);
  }, [live]);
  const more = useMutation({
    mutationFn: async (where: "before" | "after") => {
      const messages = qc.getQueryData<Talk>(talkKey(chat))?.messages ?? [];
      const edge = where === "before" ? messages[0] : messages[messages.length - 1];
      const page = await steady(qc, chat, () => readPage(chat, edge ? { [where]: edge.seq } : {}));
      patchTalk(qc, chat, (talk) => (hasEdge(talk, edge) ? withPage(talk, page, where) : talk));
    },
  });
  /** Shows another part of it: around a message, or the latest. */
  const go = useMutation({
    mutationFn: (around?: string) => readPage(chat, around ? { around } : {}),
    onSuccess: (page) => {
      qc.setQueryData<Talk>(talkKey(chat), page);
      run.current();
    },
  });
  return { ...read, more, go };
}

export function useThread(chat: string, message: string) {
  const qc = useQueryClient();
  return useQuery({
    queryKey: threadKey(chat, message),
    queryFn: () => steady(qc, chat, () => apiFetch<ChatReplies>(messagePath(chat, message, "/thread"))),
    enabled: message !== "",
    gcTime: ONLY_WHILE_OPEN,
    retry: 1,
  });
}

/** How long an answer may take before the message is sent again. */
const ANSWER_MS = 20_000;

const post = ({ chat, text, files, reply_to, key }: Unsent) =>
  apiFetch<ChatMessage>(chatPath(chat, "/messages"), {
    ...json("POST", { text, key, ...(files.length > 0 && { files: files.map((f) => f.id) }), ...(reply_to && { reply_to }) } satisfies NewChatMessage),
    signal: AbortSignal.timeout(ANSWER_MS),
  });

/** Sends what is written in chats, whatever page is open. */
export function useOutbox() {
  const qc = useQueryClient();
  useEffect(() => {
    const close = outbox.open({
      send: post,
      onSent: (m) => {
        putMessage(qc, m);
        refreshChats(qc);
        if (m.files.length > 0) aboutChanged(qc, m.chat);
      },
    });
    return () => {
      close();
      // Who signs in next in this tab finds nothing of it.
      qc.removeQueries({ queryKey: CHATS });
    };
  }, [qc]);
}

export function useChangeMessage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ message: m, text }: { message: ChatMessage; text: string }) => apiFetch<ChatMessage>(messagePath(m.chat, m.id), json("PATCH", { text })),
    onSuccess: (m) => putMessage(qc, m),
  });
}

export function useDeleteMessage(me: ChatMessage["by"]) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (m: ChatMessage) => sendOnly(messagePath(m.chat, m.id), { method: "DELETE" }),
    onSuccess: (_, m) => {
      putMessage(qc, { ...m, text: "", files: [], reactions: [], deleted: { at: new Date().toISOString(), by: me } });
      refreshChats(qc);
      aboutChanged(qc, m.chat);
      foundChanged(qc);
    },
  });
}

/** Gives the reader's reaction to a message, or takes it back. */
export function useChatReaction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ message: m, reaction, on }: { message: ChatMessage; reaction: ReactionKind; on: boolean }) =>
      apiFetch<{ reactions: ChatReaction[] }>(messagePath(m.chat, m.id, "/reaction"), json("PUT", { reaction, on })),
    onSuccess: ({ reactions }, { message }) => putMessage(qc, { ...message, reactions }),
  });
}
