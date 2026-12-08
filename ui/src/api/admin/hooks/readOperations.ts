import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// An api connection's operations that only read though their method writes
// (#2921): a draft run calls them without permission to write.

export interface ReadOperation {
  method: string;
  path: string;
  added_by: string;
  added_at: string;
}

type Marked = Pick<ReadOperation, "method" | "path">;

const path = (connection: string) => `/connection-instances/api/${encodeURIComponent(connection)}/read-operations`;
const key = (connection: string) => ["read-operations", connection];

export function useReadOperations(connection: string) {
  return useQuery({ queryKey: key(connection), queryFn: () => apiFetch<{ operations: ReadOperation[] }>(path(connection)) });
}

export function useAddReadOperation(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (op: Marked) => apiFetch(path(connection), { method: "POST", body: JSON.stringify(op) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key(connection) }),
  });
}

export function useRemoveReadOperation(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (op: Marked) => apiFetch(`${path(connection)}?${new URLSearchParams({ method: op.method, path: op.path })}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key(connection) }),
  });
}
