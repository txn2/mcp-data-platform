import { useQuery, type QueryClient } from "@tanstack/react-query";
import type { HandlerApproval } from "./code";

import { basedOn } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../portal/client";
import { one, pathOf, post } from "./keys";
import type { Param } from "./one";
import type { NamedAutomation } from "./types";

// Every version that was saved, what is different in one, and going back (#3418).

export type ChangedPart = "code" | "form" | "name" | "description" | "category" | "tags";

export interface SavedVersion {
  version: number;
  saved_at: string;
  saved_by: string;
  previous: number;
  changed?: ChangedPart[];
  /** What the person said it does differently. */
  change_summary?: string;
  lines_added: number;
  lines_removed: number;
  /** The questions of the run form that are different, by their label. */
  form: { new?: string[]; changed?: string[]; gone?: string[] };
  by_assistant?: boolean;
  by_automation?: NamedAutomation;
  saved_together?: { change_id?: string; scripts?: { id?: string; name: string; display_name?: string; version?: number }[]; others?: number };
  never_used?: boolean;
  runs_now?: boolean;
  /** The environments that run it, when the application has several. */
  environments?: string[];
  /** The roles that its runs have. Only the owner and administrators get them. */
  roles?: string[];
}

export interface SaidVersion {
  version: number;
  saved_at: string;
  saved_by: string;
  change_summary?: string;
}

export interface OneVersion extends SavedVersion {
  source: string;
  params?: Param[];
  next: number;
  /** The one it is compared with. */
  with?: { version: number; saved_at: string; source: string };
  /** The versions that lie between the two. */
  between?: SaidVersion[];
  functions?: { name: string; change: "new" | "changed" | "gone"; used?: boolean }[];
}

const keyOf = (id: string) => [...one(id), "versions"];

export const useVersions = (id: string, state: ListState, enabled = true) =>
  useServerList<SavedVersion>({ queryKey: keyOf(id), path: pathOf(id, "/versions/list"), state, people: ["saved_by"], grows: true, enabled });

const FEW = 3;

/** The last changes, for the overview. */
export const useLastVersions = (id: string) =>
  useQuery({ queryKey: [...keyOf(id), "last"], queryFn: () => apiFetch<ServerList<SavedVersion>>(pathOf(id, `/versions/list?per_page=${FEW}`)) });

/** Looks for one by its number, a day, a person or words. */
export const findVersions = (qc: QueryClient, id: string, q: string, signal: AbortSignal) =>
  qc.fetchQuery({ queryKey: [...keyOf(id), "find", q], queryFn: () => apiFetch<ServerList<SavedVersion>>(pathOf(id, `/versions/list?${new URLSearchParams({ q, per_page: "25" })}`), { signal }) });

/** One version with its code. Compared with the one before it, unless another is named; 0 for none. */
export const useVersion = (id: string, version: number | undefined, compared?: number) =>
  useQuery({
    queryKey: [...keyOf(id), "one", version, compared],
    queryFn: () => apiFetch<OneVersion>(pathOf(id, `/versions/${version}${compared === undefined ? "" : `?with=${compared}`}`)),
    enabled: version !== undefined,
    retry: false,
  });

export interface TakenVersion {
  applied?: boolean;
  handler_approval?: HandlerApproval;
  message?: string;
  version: number;
}

export const restoreVersion = (id: string, version: number, now: number, sent: { change_summary?: string; user_agreed?: boolean }) =>
  post<TakenVersion>(pathOf(id, `/versions/${version}/restore`), sent, basedOn(now));
