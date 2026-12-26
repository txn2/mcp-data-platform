import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";

// The tags on every asset (#3452). Upper and lower case make one tag, which
// each asset may write in its own way.

export interface Tag {
  /** As most assets write it. */
  tag: string;
  /** How many assets carry it. */
  count: number;
  spellings: { tag: string; count: number }[];
  /** A tag on more assets with nearly the same letters. */
  looks_like?: string;
}

const TAGS = ["admin-tags"] as const;

export const useTags = (state: ListState) => useServerList<Tag>({ queryKey: TAGS, path: "/tags/list", state, admin: true });

/** The tags with these letters, for a picker. */
export const findTags = (text: string, signal?: AbortSignal) =>
  apiFetch<ServerList<Tag>>(`/tags/list?${new URLSearchParams({ ...(text && { q: text }), per_page: "50" })}`, { signal });

/** The tag of this name, in any way of writing it. */
export function useTagNamed(name: string) {
  const wanted = name.trim().toLowerCase();
  return useQuery({
    queryKey: [...TAGS, "named", wanted],
    queryFn: async ({ signal }) => (await findTags(wanted, signal)).items.find((t) => t.tag.toLowerCase() === wanted) ?? null,
    enabled: wanted !== "",
  });
}

/** How many assets carry any of these. One that carries several counts once. */
export function useTagged(tags: string[]) {
  return useQuery({
    queryKey: [...TAGS, "count", ...tags],
    queryFn: () => apiFetch<{ assets: number }>("/tags/count", { method: "POST", body: JSON.stringify({ tags }) }).then((r) => r.assets),
    enabled: tags.length > 0,
  });
}

export type TagChange = { does: "rename"; from: string; to: string } | { does: "merge"; from: string[]; into: string } | { does: "remove"; tags: string[] };

/** Changes a tag on every asset that carries it, says so, and can take it back. */
export function useChangeTags() {
  const qc = useQueryClient();
  const again = () => { for (const key of [TAGS[0], "portal-tags", "assets", "asset"]) void qc.invalidateQueries({ queryKey: [key] }); };
  return useMutation({
    mutationFn: ({ change: { does, ...body } }: { change: TagChange; said: (moved: number) => string }) =>
      apiFetch<{ moved: number; undo?: UndoTicket }>(`/tags/${does}`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: ({ moved, undo }, { said }) => {
      toastWithUndo(said(moved), undo && (() => undoChange(undo)), again);
      again();
    },
  });
}
