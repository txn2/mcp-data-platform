import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { comesLater } from "@/lib/chat/outbox";
import { useLive } from "@/lib/liveUpdates";
import type { AlertLevel, Chat, ChatAbout, ChatHit, ChatList, ChatPerson } from "../chatTypes";
import { apiFetch } from "../client";
import { sendOnly } from "./projectHeader";

// The chats of the reader (#3602, #3603): which there are, what is new in them,
// who is in one, and starting one with somebody. What is said in a chat is in
// chatTalk.

/** Everything that was read about chats is under this. */
export const CHATS = ["chats"] as const;
const listKey = [...CHATS, "list"] as const;
const unreadKey = [...CHATS, "unread"] as const;
export const chatKey = (id: string) => [...CHATS, "one", id] as const;
const aboutKey = (id: string) => [...CHATS, "about", id] as const;
const writingKey = (id: string) => [...CHATS, "writing", id] as const;

/** What is open is read anew each time it is opened: an old state of it would hide what is new. */
export const ONLY_WHILE_OPEN = 0;

export const chatPath = (id: string, rest = "") => `/chats/${encodeURIComponent(id)}${rest}`;
const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) });

/** How often chats are read while nothing says that something is new. */
export const REREAD = 15_000;
/** While it does, for what nobody tells of: who has the portal open, and a chat of a team the reader joined. */
const SELDOM = 60_000;
const useInterval = () => (useLive() === "lost" ? REREAD : SELDOM);

export const useChats = () => useQuery({ queryKey: listKey, queryFn: () => apiFetch<ChatList>("/chats"), refetchInterval: useInterval() });

const inList = (qc: QueryClient, id: string) => qc.getQueryData<ChatList>(listKey)?.chats.find((c) => c.id === id);

/** One chat, also one that nobody wrote in yet. */
export function useChat(id: string) {
  const qc = useQueryClient();
  return useQuery({
    queryKey: chatKey(id),
    queryFn: () => apiFetch<Chat>(chatPath(id)),
    enabled: id !== "",
    placeholderData: () => inList(qc, id),
    gcTime: ONLY_WHILE_OPEN,
    refetchInterval: useInterval(),
  });
}

/** How many messages are new to the reader, in the chats they are alerted about. */
export const useUnreadChats = (enabled: boolean) =>
  useQuery({ queryKey: unreadKey, queryFn: () => apiFetch<{ unread: number }>("/chats/unread"), refetchInterval: useInterval(), enabled });

/** Reads again what shows how a chat stands: the list, the number in the bar and the head of an open one. */
export function refreshChats(qc: QueryClient) {
  for (const queryKey of [listKey, unreadKey, [...CHATS, "one"]]) void qc.invalidateQueries({ queryKey });
}

const ONCE_MS = 1_000;

/** The same when a chat changed, at most once a second: many messages can come in one moment. */
export function chatsChange(qc: QueryClient) {
  let waits: ReturnType<typeof setTimeout> | undefined;
  let again = false;
  const read = () => {
    again = false;
    refreshChats(qc);
    waits = setTimeout(() => {
      waits = undefined;
      if (again) read();
    }, ONCE_MS);
  };
  return {
    read: () => {
      if (waits === undefined) read();
      else again = true;
    },
    stop: () => clearTimeout(waits),
  };
}

/** Changes one chat wherever it was read, before the server is asked. */
function patchChat(qc: QueryClient, id: string, change: Partial<Chat>) {
  qc.setQueryData<Chat>(chatKey(id), (c) => c && { ...c, ...change });
  qc.setQueryData<ChatList>(listKey, (l) => l && { ...l, chats: l.chats.map((c) => (c.id === id ? { ...c, ...change } : c)) });
}

/** The chat with these people. The same people always have the same one. */
export function useStartChat() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (people: string[]) => apiFetch<Chat>("/chats", json("POST", { people })),
    onSuccess: (chat) => qc.setQueryData(chatKey(chat.id), chat),
  });
}

/** Keeps up to where the reader has read. A lower place makes the later messages new again. */
export function useReadChat(id: string) {
  const qc = useQueryClient();
  return useMutation({
    // One after the other, so the last place stays.
    scope: { id: `read-${id}` },
    retry: (failures, error) => failures < 3 && comesLater(error),
    mutationFn: (seq: number) => sendOnly(chatPath(id, "/read"), json("PUT", { seq })),
    onMutate: (seq) => {
      const was = qc.getQueryData<Chat>(chatKey(id))?.read_seq ?? 0;
      patchChat(qc, id, seq >= was ? { unread: 0, named: false, read_seq: seq } : { read_seq: seq });
    },
    onSettled: () => refreshChats(qc),
  });
}

export function useAlertLevel(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (level: AlertLevel) => apiFetch<{ level: AlertLevel }>(chatPath(id, "/level"), json("PUT", { level })),
    onSuccess: ({ level }) => {
      patchChat(qc, id, { level });
      refreshChats(qc);
    },
  });
}

/** Who is in a chat, its files, and the work items named in it. */
export const useAboutChat = (id: string, enabled = true) => useQuery({ queryKey: aboutKey(id), queryFn: () => apiFetch<ChatAbout>(chatPath(id, "/about")), enabled });
export const aboutChanged = (qc: QueryClient, id: string) => void qc.invalidateQueries({ queryKey: aboutKey(id) });

const searchKey = [...CHATS, "search"] as const;
export const foundChanged = (qc: QueryClient) => void qc.invalidateQueries({ queryKey: searchKey });

/** The fewest characters that are searched for in messages. */
export const SHORTEST_SEARCH = 2;

export const useChatSearch = (q: string) =>
  useQuery({
    queryKey: [...searchKey, q],
    queryFn: ({ signal }) => apiFetch<{ messages: ChatHit[]; more: boolean }>(`/chats/search?${new URLSearchParams({ q })}`, { signal }),
    enabled: [...q].length >= SHORTEST_SEARCH,
    placeholderData: keepPreviousData,
    retry: false,
  });

/** A word that somebody writes can be the last one that arrives. */
const WRITING_MS = 6_000;

/** Who is writing in an open chat. */
export function useWriters(id: string): ChatPerson[] {
  const { data } = useQuery({
    queryKey: writingKey(id),
    queryFn: () => apiFetch<{ people: ChatPerson[] }>(chatPath(id, "/writing")),
    refetchInterval: (q) => (q.state.data?.people.length ? WRITING_MS : false),
    retry: false,
  });
  return data?.people ?? [];
}

export const writersChanged = (qc: QueryClient, id: string) => void qc.invalidateQueries({ queryKey: writingKey(id) });

/** The server takes it once in this time. */
const SAY_MS = 3_000;
const said = new Map<string, number>();

/** Tells the others that the reader is writing. Nobody waits for it, and nothing is lost when it does not arrive. */
export function sayWritingIn(id: string) {
  const now = Date.now();
  if (now - (said.get(id) ?? 0) < SAY_MS) return;
  said.set(id, now);
  sendOnly(chatPath(id, "/writing"), { method: "POST" }).catch(() => undefined);
}

/** The message is sent, which ends it for the others. The next word is told at once. */
export const wroteIn = (id: string) => void said.delete(id);
