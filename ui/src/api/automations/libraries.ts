import { useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../portal/client";
import { one, pathOf, post } from "./keys";
import type { NamedAutomation } from "./types";
import type { SaidVersion, TakenVersion } from "./versions";

// The libraries an automation loads, and who loads a library (#3422).

export interface UsedLibrary {
  name: string;
  id?: string;
  display_name?: string;
  owner?: string;
  /** Instead of an owner, for one of a vendor. */
  vendor?: string;
  version: number;
  line: number;
  functions: string[];
  /** 0 where the reader may not know. */
  newest: number;
  newer?: SaidVersion[];
  problem?: "missing" | "not_trusted" | "hidden";
}

export interface LibraryChanges {
  name: string;
  from: number;
  to: number;
  functions: { name: string; change: "new" | "changed" | "gone"; used?: boolean }[];
  /** Every function the automation uses is still there. */
  fits: boolean;
}

export interface LibraryUser extends NamedAutomation {
  version: number;
  /** There is a newer one. */
  older?: boolean;
  /** It is a library too. */
  library?: boolean;
}

export const useLibraries = (id: string, enabled = true) =>
  useQuery({ queryKey: [...one(id), "libraries"], queryFn: () => apiFetch<{ libraries: UsedLibrary[]; version: number }>(pathOf(id, "/libraries")), enabled });

export const useLibraryChanges = (id: string, name: string, to: number, enabled = true) =>
  useQuery({ queryKey: [...one(id), "library-changes", name, to], queryFn: () => apiFetch<LibraryChanges>(pathOf(id, `/libraries/changes?${new URLSearchParams({ name, to: String(to) })}`)), enabled, retry: false });

export const takeLibrary = (id: string, now: number, sent: { name: string; version: number; change_summary?: string; user_agreed?: boolean }) =>
  post<TakenVersion>(pathOf(id, "/libraries/use"), sent, basedOn(now));

export const useLibraryUsers = (id: string, state: ListState, enabled = true) =>
  useServerList<LibraryUser, { line?: string; libraries?: number }>({ queryKey: [...one(id), "used-by"], path: pathOf(id, "/used-by/list"), state, people: ["owner"], enabled });
