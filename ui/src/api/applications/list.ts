import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { useServerList, type ServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import type { Application, Environment } from "./types";

// The list of applications (#3366) and making a new one (#3367).

export type NoteKind = "problems" | "blocked" | "failed_migration" | "migrations" | "unreleased" | "unknown" | "reading" | "released" | "nothing";

/** One thing to know about an application, the most serious first. */
export interface AppNote {
  kind: NoteKind;
  count?: number;
  environment?: string;
  /** The migration that failed. */
  version?: number;
}

export interface AppRow {
  id: string;
  name: string;
  description: string;
  owner_email: string;
  current_release: number;
  part_count: number;
  environments: Pick<Environment, "name" | "release">[] | null;
  /** reading: it is being counted now, and what is shown is from `counts_read_at`. failed: it cannot be counted. */
  counts_state: "read" | "reading" | "failed";
  counts_read_at?: string;
  notes: AppNote[] | null;
  projects: { id: string; name: string }[] | null;
  attributes?: { filter: string; label: string; values: string[] }[] | null;
  updated_at: string;
}

/** Everything about applications. A change to one of them makes its own part of it out of date. */
export const APPLICATIONS = ["applications"] as const;
export const LIST_KEY = [...APPLICATIONS, "list"] as const;
export const LIST_PATH = "/application-list";
/** How soon the list is read again while an application is being counted. */
export const COUNTS_AGAIN = 2_000;

/** The list does not wait for an application that is slow to count: it asks again while one is being counted. */
export function useApplicationList(state: ListState, perPage?: number) {
  return useServerList<AppRow, { reading: number }>({
    queryKey: LIST_KEY,
    path: LIST_PATH,
    state,
    perPage,
    people: ["owner"],
    found: (a) => ({ names: [a.name], text: [a.description], owners: [{ address: a.owner_email }] }),
    refetchInterval: (answer) => (answer && answer.reading > 0 ? COUNTS_AGAIN : false),
  });
}

/** Searches applications by name, for a field that picks one. */
export const findApplications = (text: string, more: Record<string, string> = {}) =>
  apiFetch<ServerList<AppRow>>(`${LIST_PATH}?${new URLSearchParams({ ...(text ? { q: text } : {}), per_page: "20", ...more })}`);

/** Whether a name is free, asked while it is typed. */
export function useNameAvailable(name: string, on = true) {
  const settled = useDebounced(name.trim(), 300);
  const read = useQuery({
    queryKey: [...APPLICATIONS, "name", settled],
    queryFn: () => apiFetch<{ available: boolean; reason?: string }>(`/application-name-available?name=${encodeURIComponent(settled)}`),
    enabled: on && settled !== "",
    staleTime: 10_000,
  });
  const known = settled === name.trim() && settled !== "" ? read.data : undefined;
  return { free: known?.available === true, taken: known && !known.available ? (known.reason ?? "This name cannot be used.") : "" };
}

export interface DatabaseChoice {
  connection: string;
  description?: string;
  problem?: string;
  /** `held_by` is the application that has the schema already. */
  schemas: { name: string; held_by?: string }[] | null;
}

export const useDatabases = (on: boolean) =>
  useQuery({
    queryKey: [...APPLICATIONS, "databases"],
    queryFn: () => apiFetch<{ connections: DatabaseChoice[] | null }>("/application-databases").then((a) => a.connections ?? []),
    enabled: on,
  });

export interface NewApplication {
  name: string;
  description: string;
  environments: string[];
  connection?: string;
  schema?: string;
}

export function useCreateApplication() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: NewApplication) => apiFetch<Application>("/applications", { method: "POST", body: JSON.stringify(input) }),
    onSuccess: ({ id, name }) => {
      void qc.invalidateQueries({ queryKey: APPLICATIONS });
      toastWithUndo(`${name} was created`, () => apiFetch(`/applications/${encodeURIComponent(id)}`, { method: "DELETE" }), () => void qc.invalidateQueries({ queryKey: APPLICATIONS }), `${name} was deleted again`);
    },
  });
}
