import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";

// Groups of assets that look alike (#3356). One is kept, the others are marked
// as outdated or moved to Trash.

export interface GroupMember {
  id: string;
  name: string;
  owner_email?: string;
  version: number;
  updated_at: string;
  status?: string;
  opens: number;
  verified?: boolean;
}

export interface AssetGroup {
  digest: string;
  /** Percent. */
  similarity: number;
  members: GroupMember[];
}

export interface GroupPage {
  groups: AssetGroup[];
  total: number;
  /** Assets in all the groups. */
  members: number;
  /** Groups marked as not duplicates. */
  dismissed: number;
  /** The reader's assets, and how many of them could be compared. */
  assets: number;
  compared: number;
  page: number;
  per_page: number;
}

const GROUPS = ["library", "duplicates", "list"];

export function useDuplicateGroups({ everyone, page, dismissed = false, enabled = true }: { everyone: boolean; page: number; dismissed?: boolean; enabled?: boolean }) {
  const asked = new URLSearchParams({ page: String(page), ...(everyone && { everyone: "true" }), ...(dismissed && { dismissed: "true", per_page: "100" }) });
  return useQuery({
    queryKey: [...GROUPS, asked.toString()],
    queryFn: () => apiFetch<GroupPage>(`/duplicates/list?${asked}`),
    placeholderData: keepPreviousData,
    enabled,
  });
}

/** What the people of the copies lose when only one is kept. */
export function useDuplicateEffect(keep: string, ids: string[]) {
  const asked = new URLSearchParams([["keep", keep], ...ids.slice(0, 50).map((id) => ["id", id])]);
  return useQuery({
    queryKey: [...GROUPS, "effect", asked.toString()],
    queryFn: () => apiFetch<{ people: number; everyone: boolean; links: number }>(`/duplicates/effect?${asked}`),
  });
}

export const againGroups = (qc: QueryClient) => qc.invalidateQueries({ queryKey: GROUPS });

export const showGroupAgain = (digest: string) => apiFetch(`/duplicates/dismissals/${encodeURIComponent(digest)}`, { method: "DELETE" });

/** Says that a group holds no duplicates. */
export function useNotDuplicates() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (digest: string) => apiFetch("/duplicates/dismissals", { method: "POST", body: JSON.stringify({ digest }) }),
    onSettled: () => againGroups(qc),
  });
}
