import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// What vendors change in the descriptions of the API catalogs (#2469, #2483),
// what uses an operation (#2485), and what upstreams said about a connection's
// operations (#2486). The shapes mirror internal/apichange and
// internal/admin/apichangeapi.

/** APICaller is one script, endpoint or prompt that uses an operation. */
export interface APICaller {
  kind: "script" | "endpoint" | "prompt";
  id: string;
  name: string;
  /** source: the saved source names it; run: a run called it; prompt: its text names it. */
  via: "source" | "run" | "prompt";
  connection?: string;
  last_seen_at?: string;
}

export interface APIChangeOp {
  id: string;
  method: string;
  path: string;
  summary?: string;
  used_by?: APICaller[];
}

export interface APIChangedOp extends APIChangeOp {
  parts: string[];
}

export interface APIChangeReport {
  from_version?: string;
  to_version?: string;
  added: APIChangeOp[];
  removed: APIChangeOp[];
  changed: APIChangedOp[];
  deprecated: APIChangeOp[];
  truncated?: boolean;
}

export type APIChangeStatus = "applied" | "pending" | "discarded" | "reported" | "superseded";

export interface APIChange {
  id: string;
  catalog_id: string;
  spec_name: string;
  status: APIChangeStatus;
  trigger: "schedule" | "manual";
  report: APIChangeReport;
  /** "3 added, 1 removed, 2 changed, 1 deprecated", with a version change. */
  summary: string;
  created_at: string;
  decided_by?: string;
  decided_at?: string;
}

export interface APIOperationUsedBy {
  operation: string;
  used_by: APICaller[];
}

export interface APIConnectionUsedBy {
  connection: string;
  catalog_id?: string;
  operations: APIOperationUsedBy[];
}

export interface APIUpstreamWarning {
  connection: string;
  operation: string;
  kind: "deprecation" | "sunset" | "removed";
  detail?: string;
  first_seen_at: string;
  last_seen_at: string;
  seen_count: number;
  notified_at?: string;
}

const specPath = (catalogID: string, specName: string) =>
  `/api-catalogs/${encodeURIComponent(catalogID)}/specs/${encodeURIComponent(specName)}`;

const oneKey = (catalogID: string) => ["api-catalogs", "one", catalogID] as const;

/** What changed at the vendor of a description, the newest first. */
export const useVendorChanges = (catalogID: string, specName: string, enabled = true) =>
  useQuery({
    queryKey: [...oneKey(catalogID), "changes", specName],
    queryFn: () => apiFetch<{ changes: APIChange[] }>(`${specPath(catalogID, specName)}/changes`),
    enabled,
  });

/** The page, its connections and their operations show what a change made of them. */
function useChanged() {
  const qc = useQueryClient();
  return () => Promise.all([["api-catalogs"], ["api-browse"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

/** Uses a new description, or keeps the old one. Somebody else may have decided first. */
export function useDecideVendorChange(catalogID: string) {
  const changed = useChanged();
  return useMutation({
    mutationFn: ({ specName, change, use }: { specName: string; change: string; use: boolean }) =>
      apiFetch(`${specPath(catalogID, specName)}/changes/${encodeURIComponent(change)}/${use ? "apply" : "discard"}`, { method: "POST" }),
    onSettled: changed,
  });
}

/** What a look at the vendor found: nothing new, or a change and what became of it. */
export interface VendorLook {
  not_modified: boolean;
  change?: APIChange;
}

export function useLookForChanges(catalogID: string) {
  const changed = useChanged();
  return useMutation({
    mutationFn: (specName: string) => apiFetch<VendorLook>(`${specPath(catalogID, specName)}/refresh`, { method: "POST" }),
    onSettled: changed,
  });
}

export function useOperationUsedBy(catalogID: string, specName: string, operationID: string, enabled = true) {
  return useQuery({
    queryKey: ["api-catalogs", catalogID, "specs", specName, "operations", operationID, "used-by"],
    queryFn: () =>
      apiFetch<APIOperationUsedBy>(
        `${specPath(catalogID, specName)}/operations/${encodeURIComponent(operationID)}/used-by`,
      ),
    enabled: enabled && !!catalogID && !!specName && !!operationID,
  });
}

export function useConnectionUsedBy(connection: string) {
  return useQuery({
    queryKey: ["connection-instances", "api", connection, "used-by"],
    queryFn: () =>
      apiFetch<APIConnectionUsedBy>(`/connection-instances/api/${encodeURIComponent(connection)}/used-by`),
    enabled: !!connection,
  });
}

export function useConnectionWarnings(connection: string) {
  return useQuery({
    queryKey: ["connection-instances", "api", connection, "warnings"],
    queryFn: () =>
      apiFetch<{ connection: string; warnings: APIUpstreamWarning[] }>(
        `/connection-instances/api/${encodeURIComponent(connection)}/warnings`,
      ),
    enabled: !!connection,
  });
}
