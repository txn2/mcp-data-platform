import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ListView, ListViews } from "@/components/ui/list-views";
import type { ListLook } from "@/lib/list";
import { apiFetch } from "../client";

type Change = { method: "POST"; view: { name: string; look: ListLook } } | { method: "PATCH"; id: string; view: { name?: string; look?: ListLook } } | { method: "DELETE"; id: string };

/** The views of a list: the ones that come with it, and the reader's own. `list` names it for good, such as "assets". */
export function useListViews(list: string, ready: ListView[]): ListViews {
  const qc = useQueryClient();
  const key = ["list-views", list];
  const { data } = useQuery({ queryKey: key, queryFn: () => apiFetch<{ views: ListView[] }>(`/list-views?list=${encodeURIComponent(list)}`), staleTime: 60_000 });
  const change = useMutation({
    mutationFn: (c: Change) =>
      apiFetch(`/list-views${"id" in c ? `/${encodeURIComponent(c.id)}` : ""}`, { method: c.method, body: "view" in c ? JSON.stringify(c.method === "POST" ? { list, ...c.view } : c.view) : undefined }),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });
  const done = async (c: Change) => { await change.mutateAsync(c); };
  // Without the reader's own there is nowhere to keep one.
  if (!data) return { ready };
  return {
    ready,
    own: data.views,
    onSave: (name, look) => done({ method: "POST", view: { name, look } }),
    onRename: (id, name) => done({ method: "PATCH", id, view: { name } }),
    onUpdate: (id, look) => done({ method: "PATCH", id, view: { look } }),
    onDelete: (id) => done({ method: "DELETE", id }),
    onRestore: ({ name, look }) => done({ method: "POST", view: { name, look } }),
  };
}
