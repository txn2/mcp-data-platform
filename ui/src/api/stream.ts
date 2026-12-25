import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";

import type { ListState } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import { listQuery, type ServerList } from "./list";
import { apiFetch } from "./portal/client";

/**
 * A server list that is read from the top and grows on request, such as
 * notifications. What was read stays where it is while more comes.
 */
export function useStream<R extends { id: string | number }, X = object>({ queryKey, path, state, perPage = 50, enabled = true }: {
  queryKey: readonly unknown[];
  path: string;
  state: ListState;
  perPage?: number;
  enabled?: boolean;
}) {
  const typed = useDebounced(state.q, 250);
  const asked = { ...state, q: typed };
  const read = useInfiniteQuery({
    queryKey: [...queryKey, path, listQuery({ ...asked, page: 1 }, perPage)],
    queryFn: ({ pageParam }) => apiFetch<ServerList<R> & X>(`${path}?${listQuery({ ...asked, page: pageParam }, perPage)}`),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (pages.length * perPage < last.total ? pages.length + 1 : undefined),
    placeholderData: keepPreviousData,
    enabled,
    // Rows that arrived must not move the ones being read.
    refetchOnWindowFocus: false,
  });
  const pages = read.data?.pages ?? [];
  // A row can stand on two pages when others came in between.
  const rows = [...new Map(pages.flatMap((p) => p.items).map((r) => [r.id, r])).values()];
  const first = pages[0];
  return { rows, first, total: first?.total ?? 0, all: first?.all ?? 0, searching: read.isPlaceholderData || typed !== state.q, read };
}
