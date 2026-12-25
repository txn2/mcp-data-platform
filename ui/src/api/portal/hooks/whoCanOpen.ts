import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";

// Who can open a thing, and what uses it, asked of an asset, a collection or a
// file the same way.

export interface WhoCanOpen {
  total: number;
  /** The reader may know how many. */
  counted: boolean;
  /** The reader may know who. */
  named: boolean;
  people: { email: string; why: string[]; owner?: boolean }[];
  personas: { name: string; people?: number }[];
  everyone: boolean;
  link: boolean;
}

export type OpenKind = "assets" | "collections" | "resources";

export function useWhoCanOpen(kind: OpenKind, id: string, enabled = true) {
  return useQuery({ queryKey: ["shares", "who", kind, id], queryFn: () => apiFetch<WhoCanOpen>(`/${kind}/${encodeURIComponent(id)}/who-can-open`), enabled: enabled && id !== "" });
}

export interface UseItem {
  kind: string;
  id: string;
  name: string;
  href?: string;
}

export interface UseList {
  data: UseItem[];
  total: number;
  /** How many the reader cannot open. */
  hidden: number;
}

/** What names this thing, and for an asset what it names itself. */
export function useItemUses(kind: OpenKind, id: string, enabled = true) {
  return useQuery({ queryKey: ["uses", kind, id], queryFn: () => apiFetch<{ used_by: UseList; uses?: UseList }>(`/${kind}/${encodeURIComponent(id)}/uses`), enabled: enabled && id !== "" });
}
