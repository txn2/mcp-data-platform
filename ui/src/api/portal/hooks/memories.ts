import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, bulk, type BulkResult, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { InsightStatus, TableRef } from "./insights";

// Memory (#3341): what the reader's assistant remembers about them.

export type MemoryStatus = "in_use" | "out_of_date" | "replaced" | "forgotten";
export type MemoryKind = "personal_preference" | "episodic_event" | "business_knowledge" | "operational_rule" | "schema_entity";

export interface Memory {
  id: string;
  name: string;
  status: MemoryStatus;
  kind: MemoryKind;
  tables: TableRef[];
  since: string;
  /** Set when it is also an insight, which has the same id. */
  insight?: InsightStatus | "taken_back";
  may: { correct: boolean; still_right: boolean; forget: boolean; remember: boolean; delete: boolean };
  version: string;
}

export interface MemoryDetail extends Memory {
  text: string;
  name_is_all: boolean;
  /** Why it may be out of date. */
  why?: string;
  newer?: { id: string; name: string; status: MemoryStatus; deleted: boolean };
  /** persona: the assistants of people with it get the memory too, when they use one of its tables. */
  readers: { who: "you" | "assistant" | "reviewers" | "everyone"; persona?: string };
  used: boolean;
  /** When a forgotten one is deleted by itself. */
  deleted_at?: string;
  /** What the kind can be changed to. */
  kinds?: MemoryKind[];
  /** The last change that an administrator made. */
  changed?: { by: string; at: string };
  undo?: UndoTicket;
}

const MEMORIES = ["memories"] as const;
const PATH = "/memory/records";
const at = (id: string, rest = "") => `${PATH}/${encodeURIComponent(id)}${rest}`;
const oneKey = (id: string) => [...MEMORIES, "one", id];

export const useMemories = (state: ListState) => useServerList<Memory>({ queryKey: MEMORIES, path: `${PATH}/list`, state });

export const useMemoryRecord = (id: string) => useQuery({ queryKey: oneKey(id), queryFn: () => apiFetch<MemoryDetail>(at(id)), retry: false });

/** A memory can be an insight as well, so both are read again. */
export function useRefreshMemories() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: MEMORIES });
    void qc.invalidateQueries({ queryKey: ["insights"] });
  };
}

function useChanged<V>(send: (v: V) => Promise<MemoryDetail>) {
  const qc = useQueryClient();
  const refresh = useRefreshMemories();
  return useMutation({
    mutationFn: send,
    onSuccess: (memory) => {
      qc.setQueryData(oneKey(memory.id), memory);
      refresh();
    },
  });
}

export const useCorrectMemory = () =>
  useChanged(({ memory, ...body }: { memory: Pick<Memory, "id" | "version">; text: string; kind: MemoryKind }) =>
    apiFetch<MemoryDetail>(at(memory.id), { method: "PUT", headers: basedOn(memory.version), body: JSON.stringify(body) }));

export type MemoryStep = "still-right" | "forget" | "remember";

export const useMemoryStep = () => useChanged(({ id, step }: { id: string; step: MemoryStep }) => apiFetch<MemoryDetail>(at(id, `/${step}`), { method: "POST" }));

export function useForgetMany() {
  const refresh = useRefreshMemories();
  return useMutation({ mutationFn: (ids: string[]) => bulk(`${PATH}/bulk`, "forget", ids) as Promise<BulkResult & { undo?: UndoTicket }>, onSuccess: refresh });
}

export function useDeleteMemory() {
  const refresh = useRefreshMemories();
  return useMutation({ mutationFn: (id: string) => apiFetch<void>(at(id), { method: "DELETE" }), onSuccess: refresh });
}
