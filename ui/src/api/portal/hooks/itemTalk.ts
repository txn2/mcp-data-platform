import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { useLiveItem } from "@/lib/live/items";
import { apiFetch } from "../client";
import { setConversationStatus, type FullConversation } from "./conversations";
import { refreshThreads, useAppendThreadEvent, useCreateThread } from "./threads";

const AT_ONCE = 200;
/** What the page asks for while it is open: the conversations written in last. */
const LATEST = 50;
const EVERY_MS = 20_000;

/** One conversation with everything in it, the first message first. */
export type ItemConversation = Pick<FullConversation, "id" | "kind" | "status" | "events">;

interface Talk {
  items: ItemConversation[];
  total: number;
}

/** What is posted: the text, and references to its files. */
export interface Written {
  body: string;
  attachments?: string[];
}

const readPage = (item: string, page: number, size: number, signal: AbortSignal) =>
  apiFetch<Talk>(`/threads/of-page?${new URLSearchParams({ knowledge_page_id: item, page: String(page), per_page: String(size) })}`, { signal });

/** Everything people say about one item. After the first page the others are read at the same time. */
async function readAll(item: string, signal: AbortSignal): Promise<Talk> {
  const first = await readPage(item, 1, AT_ONCE, signal);
  const more = Math.max(0, Math.ceil(first.total / AT_ONCE) - 1);
  const rest = await Promise.all(Array.from({ length: more }, (_, i) => readPage(item, i + 2, AT_ONCE, signal)));
  return { items: [first, ...rest].flatMap((p) => p.items), total: first.total };
}

export const isSettled = (c?: Pick<ItemConversation, "status">) => c?.status === "resolved" || c?.status === "wont_fix";

const NONE: ItemConversation[] = [];

/** The whole talk with what was read last put over it. Each conversation is there once, though somebody wrote between two pages. */
function together(all: Talk | undefined, latest: Talk | undefined): ItemConversation[] {
  if (!all) return NONE;
  return [...new Map([...all.items, ...(latest?.items ?? [])].map((c) => [c.id, c])).values()];
}

/**
 * Everything people say about one item, in no order. It is read whole, and
 * while the page is open the latest of it again when the server says that
 * something was said (#3601), and every 20 seconds in case it does not.
 */
export function useItemTalk(item: string) {
  const qc = useQueryClient();
  const create = useCreateThread();
  const append = useAppendThreadEvent();
  const all = useQuery({ queryKey: ["threads", "of-page", item], queryFn: ({ signal }) => readAll(item, signal) });
  // Everything was read just now, so the first look at the latest comes later.
  const [watching, setWatching] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setWatching(true), EVERY_MS);
    return () => clearTimeout(t);
  }, []);
  const latest = useQuery({
    queryKey: ["threads", "of-page-latest", item],
    queryFn: ({ signal }) => readPage(item, 1, LATEST, signal),
    enabled: watching && all.isSuccess,
    refetchInterval: EVERY_MS,
    staleTime: EVERY_MS,
    retry: false,
  });
  const { refetch: look } = latest;
  useLiveItem("knowledge_page", item, () => void look());

  // A read of everything is newer than the last look at the latest when it ended later.
  const fresher = latest.data && latest.dataUpdatedAt >= all.dataUpdatedAt ? latest.data : undefined;
  const conversations = useMemo(() => together(all.data, fresher), [all.data, fresher]);

  // One that was deleted, or more new ones than were read, shows as another total.
  const { refetch } = all;
  const asked = useRef<Talk>(undefined);
  useEffect(() => {
    if (!fresher || asked.current === fresher || fresher.total === conversations.length) return;
    asked.current = fresher;
    void refetch();
  }, [fresher, conversations.length, refetch]);

  const status = async (id: string, to: "open" | "resolved") => {
    await setConversationStatus(id, to);
    refreshThreads(qc);
  };
  return {
    conversations,
    loading: all.isPending,
    failed: all.isError && !all.data,
    again: () => void refetch(),
    start: (said: Written) => create.mutateAsync({ kind: "comment", target_type: "knowledge_page", knowledge_page_id: item, format: "markdown", ...said }),
    /** An answer to something that was resolved opens it again. */
    answer: async (id: string, said: Written) => {
      await append.mutateAsync({ threadId: id, event_type: "comment", format: "markdown", ...said });
      if (isSettled(conversations.find((c) => c.id === id))) await status(id, "open").catch(() => undefined);
    },
    settle: (id: string) => status(id, "resolved"),
    open: (id: string) => status(id, "open"),
  };
}

export type ItemTalk = ReturnType<typeof useItemTalk>;
