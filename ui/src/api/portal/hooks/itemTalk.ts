import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { FullConversation } from "./conversations";
import { answerConversation, setConversationStatus } from "./conversations";
import { refreshThreads, useCreateThread } from "./threads";

const AT_ONCE = 50;

interface Talk {
  items: ItemConversation[];
  total: number;
}

/** One conversation with everything in it, the first message first. */
export type ItemConversation = Pick<FullConversation, "id" | "kind" | "status" | "events">;

/**
 * Everything people say about one item, the conversation written in last first.
 */
export function useItemTalk(item: string | undefined) {
  const qc = useQueryClient();
  const create = useCreateThread();
  const read = useInfiniteQuery({
    queryKey: ["threads", "of-page", item],
    queryFn: ({ pageParam, signal }) => apiFetch<Talk>(`/threads/of-page?${new URLSearchParams({ knowledge_page_id: item!, page: String(pageParam), per_page: String(AT_ONCE) })}`, { signal }),
    enabled: Boolean(item),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (pages.length * AT_ONCE < last.total ? pages.length + 1 : undefined),
  });
  // Somebody may have written between two pages, which moves a conversation into the next one.
  const conversations = [...new Map(read.data?.pages.flatMap((p) => p.items).map((c) => [c.id, c])).values()];
  return {
    conversations,
    loading: read.isPending,
    failed: read.isError,
    more: read.hasNextPage,
    showMore: () => void read.fetchNextPage(),
    again: () => refreshThreads(qc),
    start: (body: string) => create.mutateAsync({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: item, body }).then(() => undefined),
    answer: async (id: string, body: string) => {
      await answerConversation(id, body);
      if (conversations.find((c) => c.id === id)?.status === "resolved") await setConversationStatus(id, "open").catch(() => undefined);
      refreshThreads(qc);
    },
    settle: async (id: string) => {
      await setConversationStatus(id, "resolved");
      refreshThreads(qc);
    },
  };
}

export type ItemTalk = ReturnType<typeof useItemTalk>;
