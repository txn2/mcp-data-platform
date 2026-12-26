import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { againTables, type ScratchRow } from "./scratch";

// The tables a connection has, compared with the list of tables (#3431).

const KEY = ["table-reconcile"] as const;

export interface PlaceFindings {
  name: string;
  leftover: number;
  missing: number;
  elsewhere: number;
  findings: number;
  /** It could not be compared. */
  failed: boolean;
}

interface Registration {
  id: string;
  table: string;
  source_kind: "resource" | "asset" | "webhook";
  location: string;
  registered_by: string;
}

/** A table that nothing in the list names. Without a source it was made outside the portal. */
export interface Leftover {
  table: string;
  location: string;
  source?: { kind: "resource" | "asset"; id: string; name?: string; exists: boolean };
  /** It can be removed. */
  provable: boolean;
}

export interface MissingTable {
  registration: Registration;
  table?: ScratchRow;
  provable: boolean;
}

export interface Elsewhere {
  registration: Registration;
  table?: ScratchRow;
  /** Where it reads. */
  location: string;
}

export interface Compared {
  connection: string;
  orphans: Leftover[];
  missing: MissingTable[];
  drifted: Elsewhere[];
  /** The connection has more tables than one comparison reads. */
  truncated: boolean;
}

export type Removal = { action: "drop"; table: string } | { action: "forget"; registration_id: string };
export interface Outcome {
  action: Removal["action"];
  table?: string;
  registration_id?: string;
  done: boolean;
  reason?: string;
}

export const useTablePlacesFound = () =>
  useQuery({ queryKey: [...KEY, "places"], queryFn: () => apiFetch<{ connections: PlaceFindings[] }>("/tables/reconcile/connections").then((r) => r.connections) });

export const useCompared = (connection: string) =>
  useQuery({ queryKey: [...KEY, "one", connection], queryFn: () => apiFetch<Compared>(`/tables/reconcile?${new URLSearchParams({ connection })}`), enabled: connection !== "", retry: false });

export function useRemoveFound(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (repair: Removal[]) => apiFetch<{ outcomes: Outcome[] }>("/tables/reconcile", { method: "POST", body: JSON.stringify({ connection, repair }) }).then((r) => r.outcomes),
    onSettled: () => againTables(qc),
  });
}
