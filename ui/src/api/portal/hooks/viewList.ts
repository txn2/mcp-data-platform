import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { useServerList } from "@/api/list";
import { fromAddress, toAddress, type ListLook, type ListState } from "@/lib/list";
import { termsOf, withTerms } from "@/components/attributes/termList";
import { apiFetch, apiFetchRaw } from "../client";
import type { SavedView, ViewLayout, ViewShare, ViewShareRequest } from "./views";

// Views of Assets (#3358, #3359): a search, filters and an order that were
// given a name, and can be shared.

/** The view as a question to the list of assets. */
export interface ViewQuestion {
  q?: string;
  filters: Record<string, string[]>;
  attributes: string[];
  sort: string;
  /** What the collections and projects among the filters are called. */
  names?: Record<string, string>;
  /** How many of its collections the reader cannot open. */
  hidden_collections?: number;
}

export interface ViewRow extends SavedView {
  list?: ViewQuestion;
  mine: boolean;
  starred: boolean;
  shared_with?: { people: number; personas: number; everyone: boolean };
}

export const VIEW_LISTS = ["views", "list"];

export const useViewList = (state: ListState) => useServerList<ViewRow>({ queryKey: VIEW_LISTS, path: "/views/list", state, people: ["owner"] });

/** The views the reader can open, for the menu over the assets. */
export const useViewsOfAssets = () =>
  useQuery({ queryKey: [...VIEW_LISTS, "menu"], queryFn: () => apiFetch<{ items: ViewRow[] }>("/views/list?per_page=200&sort=name").then((r) => r.items) });

const sortOf = (text: string) => fromAddress(new URLSearchParams(text ? { sort: text } : {}).toString()).sort;
const sortText = (sort: ListLook["sort"]) => new URLSearchParams(toAddress({ q: "", filters: {}, sort, flipped: [], page: 1, layout: "rows", view: null })).get("sort") ?? "";

/** What a view shows, as the list of assets keeps it. */
export const lookOfView = ({ list }: Pick<ViewRow, "list">): ListLook => ({
  q: list?.q ?? "",
  filters: withTerms(list?.filters ?? {}, list?.attributes ?? []),
  sort: sortOf(list?.sort ?? ""),
  flipped: [],
});

/** The other way about, to save it. */
export const questionOf = ({ q, filters, sort }: Pick<ListLook, "q" | "filters" | "sort">): ViewQuestion => ({
  q: q.trim(),
  filters: Object.fromEntries(Object.entries(withTerms(filters, [])).filter(([, v]) => v.length > 0)),
  attributes: termsOf(filters),
  sort: sortText(sort),
});

export interface ViewSent {
  name: string;
  description: string;
  list: ViewQuestion;
  layout: ViewLayout;
}

/** Reads again whatever shows a view. */
export function againViews(qc: QueryClient) {
  for (const key of ["views", "library"]) void qc.invalidateQueries({ queryKey: [key] });
}

export function useMakeView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (sent: ViewSent) => apiFetch<ViewRow>("/views", { method: "POST", body: JSON.stringify(sent) }),
    onSuccess: () => againViews(qc),
  });
}

export const saveView = ({ id, since, ...sent }: Partial<ViewSent> & { id: string; since?: string }) =>
  apiFetch<ViewRow>(`/views/${encodeURIComponent(id)}`, { method: "PATCH", headers: basedOn(since), body: JSON.stringify(sent) });

export function useSaveView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: saveView,
    onSuccess: (view) => {
      // Its own page shows it as saved at once, not as it was until it is read again.
      qc.setQueryData(["views", "one", view.id], view);
      againViews(qc);
    },
  });
}

/** Moves a view to Trash. */
export function useTrashView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const res = await apiFetchRaw(`/views/${encodeURIComponent(id)}`, { method: "DELETE" });
      if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { detail?: string }).detail ?? res.statusText);
    },
    onSuccess: () => againViews(qc),
  });
}

export const restoreView = (id: string) => apiFetchRaw(`/trash/view/${encodeURIComponent(id)}/restore`, { method: "POST" }).then((res) => { if (!res.ok) throw new Error(res.statusText); });

export function useStarView() {
  const qc = useQueryClient();
  const show = (id: string, starred: boolean) =>
    qc.setQueriesData<{ items?: ViewRow[] }>({ queryKey: VIEW_LISTS }, (page) => (page?.items ? { ...page, items: page.items.map((v) => (v.id === id ? { ...v, starred } : v)) } : page));
  return useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => apiFetch(`/favorites/view/${encodeURIComponent(id)}`, { method: on ? "PUT" : "DELETE" }),
    onMutate: ({ id, on }) => show(id, on),
    onError: (_, { id, on }) => show(id, !on),
    onSettled: () => againViews(qc),
  });
}

/** Who a view is shared with. Only its owner and administrators are told. */
export function useViewShares(id: string) {
  return useQuery({ queryKey: ["views", "shares", id], queryFn: () => apiFetch<{ shares: ViewShare[] | null }>(`/views/${encodeURIComponent(id)}/shares`).then((r) => r.shares ?? []) });
}

/** What Share saves: who gets what, and which shares end. */
export interface ViewShareChange {
  give: ViewShareRequest[];
  end: string[];
}

export function useChangeViewShares(id: string) {
  const qc = useQueryClient();
  const path = `/views/${encodeURIComponent(id)}/shares`;
  return useMutation({
    mutationFn: async ({ give, end }: ViewShareChange) => {
      const done = await Promise.allSettled([
        ...give.map((body) => apiFetch(path, { method: "POST", body: JSON.stringify(body) })),
        ...end.map((share) => apiFetch(`${path}/${encodeURIComponent(share)}`, { method: "DELETE" })),
      ]);
      const failed = done.filter((d) => d.status === "rejected");
      if (failed.length === 0) return;
      const why = (failed[0]!.reason as Error).message;
      throw new Error(failed.length === done.length ? `The changes could not be saved. ${why}` : `${failed.length} of ${done.length} changes could not be saved. ${why}`);
    },
    onSettled: () => againViews(qc),
  });
}

/** One view, for its page. */
export function useOneView(id: string) {
  return useQuery({ queryKey: ["views", "one", id], queryFn: () => apiFetch<ViewRow>(`/views/${encodeURIComponent(id)}`), retry: (n, e) => ((e as { status?: number }).status ?? 500) >= 500 && n < 1 });
}
