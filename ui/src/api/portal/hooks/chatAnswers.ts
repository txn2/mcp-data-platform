import { useCallback, useEffect, useRef } from "react";
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { Chat, ChatMessage, NewReply } from "../chatTypes";
import { apiFetch } from "../client";
import { CHATS, chatPath } from "./chats";

// The replies for the reader in the threads of a chat (#3602). The chat shows
// none of them, so each is kept here until its thread was opened.

interface Answers {
  /** Up to here they were asked for. */
  to: number;
  /** The ones whose thread was not opened since, the newest first. */
  waiting: NewReply[];
}

const answersKey = (chat: string) => [...CHATS, "answers", chat] as const;
const NONE: NewReply[] = [];

/** Reads which there are now, or leaves out the ones that were deleted. */
export function answersChanged(qc: QueryClient, chat: string, changed: ChatMessage[]) {
  const gone = changed.filter((m) => m.deleted).map((m) => m.id);
  if (gone.length > 0) qc.setQueryData<Answers>(answersKey(chat), (a) => a && { ...a, waiting: a.waiting.filter((r) => !gone.includes(r.message)) });
  if (changed.some((m) => m.reply_to && !m.mine && !m.deleted)) void qc.invalidateQueries({ queryKey: answersKey(chat) });
}

/** The replies for the reader that came since they read the chat, until they open the thread of each. */
export function useAnswers({ id, read_seq }: Chat) {
  const qc = useQueryClient();
  const opened = useRef(read_seq);
  const { data } = useQuery({
    queryKey: answersKey(id),
    queryFn: async (): Promise<Answers> => {
      const known = () => qc.getQueryData<Answers>(answersKey(id));
      const after = Math.max(opened.current, known()?.to ?? 0);
      const { replies } = await apiFetch<{ replies: NewReply[] }>(chatPath(id, `/replies?after=${after}`));
      // A thread can have been opened while this was asked.
      return { to: Math.max(after, ...replies.map((r) => r.seq)), waiting: [...replies, ...(known()?.waiting ?? [])] };
    },
    refetchOnMount: "always",
    // They wait for as long as the portal is open.
    gcTime: Infinity,
    retry: 1,
  });
  return { to: data?.to ?? 0, waiting: data?.waiting ?? NONE };
}

/** The thread of `root` is open and somebody looks at it, so nothing in it waits any longer. */
export function useSeenAnswers(chat: string, root: string, waiting: NewReply[], looks: boolean) {
  const qc = useQueryClient();
  const see = useCallback(() => qc.setQueryData<Answers>(answersKey(chat), (a) => a && { ...a, waiting: a.waiting.filter((r) => r.thread !== root) }), [qc, chat, root]);
  const some = waiting.some((r) => r.thread === root);
  useEffect(() => {
    if (looks && some) see();
  }, [looks, some, see]);
}
