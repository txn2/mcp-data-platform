import { useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../portal/client";
import { one, pathOf, put, remove } from "./keys";

// What an automation wrote, and what it remembers from one run to the next (#3420).

export interface AutomationFile {
  kind: "asset" | "resource" | "collection";
  id: string;
  name: string;
  owner: string;
  content_type?: string;
  deleted?: boolean;
  /** It belongs to somebody other than the owner of the automation. */
  others?: boolean;
  /** false: it was there before the automation wrote to it. */
  created: boolean;
  first_at: string;
  written_at: string;
  times: number;
  version?: number;
}

export type MemoryValues = Record<string, unknown>;

export interface Memory {
  state: MemoryValues;
  /** How often it was written. 0: never. */
  revision: number;
  updated_at?: string;
  /** The run that saved it last, or the person who changed it. */
  run_id?: string;
  updated_by?: string;
  /** What it was before the last change by hand. */
  replaced?: { state: MemoryValues; revision: number; by: string; at: string };
}

export const useFilesOf = (id: string, state: ListState, perPage: number) => useServerList<AutomationFile>({ queryKey: [...one(id), "files"], path: pathOf(id, "/files/list"), state, perPage });

export const memoryKey = (id: string) => [...one(id), "memory"];

export const useMemory = (id: string) => useQuery({ queryKey: memoryKey(id), queryFn: () => readMemory(id) });

export const readMemory = (id: string) => apiFetch<Memory>(pathOf(id, "/state"));

/** Refused when a run saved the memory since that revision. */
export const saveMemory = (id: string, state: MemoryValues, revision: number) => put<Memory>(pathOf(id, "/state"), { state }, basedOn(revision));

export const clearMemory = (id: string) => remove<Memory>(pathOf(id, "/state"));
