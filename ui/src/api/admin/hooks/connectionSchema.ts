import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { APICaller } from "./apiChanges";
import { connectionPath, CONNECTIONS } from "./connectionList";

// What the portal knows of a GraphQL API: the schema it holds, reading it
// again, and one that is uploaded (#3465).

export type SchemaProblem = "not_given" | "no_answer" | "firewall" | "too_large" | "sign_in" | "no_catalog" | "other";

export interface ChangedOperation {
  operation_id: string;
  name: string;
  what?: string[];
  used_by?: APICaller[];
}

/** What another schema brings. Each list holds 200 at most; the totals are whole. */
export interface SchemaDifference {
  removed?: ChangedOperation[];
  changed?: ChangedOperation[];
  added?: ChangedOperation[];
  totals: { removed: number; changed: number; added: number; in_use: number };
  /** There was none before. */
  first?: boolean;
}

export interface SchemaState {
  connection: string;
  /** Empty while the portal has none. */
  schema_hash?: string;
  source?: "introspection" | "upload" | "catalog";
  fetched_at?: string;
  operation_count: number;
  reads: number;
  changes: number;
  uploaded_by?: string;
  catalog_id?: string;
  error?: string;
  error_kind?: SchemaProblem;
  can_change: boolean;
  difference?: SchemaDifference;
}

export interface CheckedSchema {
  schema_hash: string;
  operation_count: number;
  /** The schema it was compared with. */
  held?: string;
  difference: SchemaDifference;
}

const schemaPath = (name: string, rest: string) => `${connectionPath("graphql", name)}${rest}`;
const keyOf = (name: string, part: string) => [...CONNECTIONS, "graphql", name, part];
const AS_TEXT = { "Content-Type": "text/plain" };

export const useSchema = (name: string) => useQuery({ queryKey: keyOf(name, "schema"), queryFn: () => apiFetch<SchemaState>(schemaPath(name, "/schema")) });

/** What calls each operation. Those that nothing uses are not in it. */
export const useSchemaUses = (name: string) =>
  useQuery({ queryKey: keyOf(name, "used-by"), queryFn: () => apiFetch<{ operations: { operation_id: string; used_by: APICaller[] }[] | null }>(schemaPath(name, "/used-by")) });

export const checkSchema = (name: string, text: string) => apiFetch<CheckedSchema>(schemaPath(name, "/schema/check"), { method: "POST", headers: AS_TEXT, body: text });

/** Reads the schema from where it comes from, or takes the text. `held`: the one it was compared with. */
export function useNewSchema(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ text = "", held }: { text?: string; held?: string }) =>
      apiFetch<SchemaState>(schemaPath(name, `/refresh-schema${held === undefined ? "" : `?${new URLSearchParams({ held })}`}`), { method: "POST", headers: AS_TEXT, body: text }),
    onSuccess: (state) => qc.setQueryData(keyOf(name, "schema"), state),
    // The operations, what uses them, and how the connection stands.
    onSettled: () => qc.invalidateQueries({ queryKey: CONNECTIONS }),
  });
}
