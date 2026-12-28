import { useQuery } from "@tanstack/react-query";

import type { ServerList } from "@/api/list";
import { apiFetch } from "../client";

interface Asked<T, M> {
  /** The key of the section's own list, so that what changes the section changes this too. */
  section: readonly unknown[];
  path: string;
  query: [string, string | number][];
  on: boolean;
  /** How soon it is read again, while something in it is under way. */
  again?: (answer: ServerList<T> & M) => number | false;
}

/** The first items of a section's list, for a widget of Home. */
export function useHomeList<T, M = unknown>({ section, path, query, on, again }: Asked<T, M>) {
  const asked = new URLSearchParams(query.map(([name, value]) => [name, String(value)])).toString();
  return useQuery({
    queryKey: [...section, "home", asked],
    queryFn: () => apiFetch<ServerList<T> & M>(`${path}?${asked}`),
    enabled: on,
    // What was just opened or started elsewhere is in it when Home is shown again.
    staleTime: 0,
    refetchInterval: (q) => (again && q.state.data ? again(q.state.data) : false),
  });
}
