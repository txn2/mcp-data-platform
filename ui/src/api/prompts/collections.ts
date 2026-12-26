import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { againPrompts, askPrompts } from "./prompts";
import type { PromptGroup } from "./types";

// The collections that prompts are kept in (#3426). Each prompt is in one at most.

const KEY = ["prompt-collections"] as const;

export function usePromptGroups() {
  return useQuery({ queryKey: KEY, queryFn: () => askPrompts<{ data: PromptGroup[]; total: number }>("/prompt-collections") });
}

export function useGroupNameFree(name: string, id?: string) {
  const q = new URLSearchParams({ name, ...(id && { id }) });
  return useQuery({ queryKey: [...KEY, "name", q.toString()], queryFn: () => askPrompts<{ available: boolean; reason?: string }>(`/prompt-collections/name-available?${q}`), enabled: name !== "", staleTime: 10_000 });
}

export interface GroupFields {
  name: string;
  description?: string;
}

export const createGroup = (fields: GroupFields) => askPrompts<PromptGroup>("/prompt-collections", { method: "POST", body: JSON.stringify(fields) });
export const changeGroup = ({ id, base_version }: Pick<PromptGroup, "id" | "base_version">, fields: GroupFields) =>
  askPrompts<PromptGroup>(`/prompt-collections/${encodeURIComponent(id)}`, { method: "PUT", headers: basedOn(base_version), body: JSON.stringify(fields) });

/** Runs one change of a collection and reads the collections and the prompts again. */
export function useChangeGroups<V, R>(change: (value: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: change, onSettled: () => againPrompts(qc) });
}

export const deleteGroup = (id: string) => askPrompts<void>(`/prompt-collections/${encodeURIComponent(id)}`, { method: "DELETE" });
