import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import type { CurrentCode, Secret, SecretInput, SecretList } from "../types";

// Stored secrets (#2051).

const KEY = ["secrets"] as const;

// A connection's page says which secrets it waits for (#3199), so what a
// secret becomes changes what the connections read as well.
const CONNECTIONS_KEY = ["connection-instances"] as const;

/** reread refreshes the secrets, and the connections that may name one. */
function reread(qc: ReturnType<typeof useQueryClient>) {
  void qc.invalidateQueries({ queryKey: KEY });
  void qc.invalidateQueries({ queryKey: CONNECTIONS_KEY });
}

export function useSecrets() {
  return useQuery({
    queryKey: KEY,
    queryFn: () => apiFetch<SecretList>("/secrets"),
  });
}

export function useSecret(name: string) {
  return useQuery({
    queryKey: [...KEY, name],
    queryFn: () => apiFetch<Secret>(`/secrets/${encodeURIComponent(name)}`),
    enabled: !!name,
  });
}

/** useSecretCode reads a totp secret's current code, only when enabled. */
export function useSecretCode(name: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEY, name, "code"],
    queryFn: () => apiFetch<CurrentCode>(`/secrets/${encodeURIComponent(name)}/code`),
    enabled: enabled && !!name,
    staleTime: 0,
    gcTime: 0,
  });
}

/** usePutSecret creates the secret or changes it; the name is in the path. */
export function usePutSecret() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, body }: { name: string; body: SecretInput }) =>
      apiFetch<Secret>(`/secrets/${encodeURIComponent(name)}`, {
        method: "PUT",
        body: JSON.stringify(body),
      }),
    onSuccess: () => reread(qc),
  });
}

export function useDeleteSecret() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      const res = await apiFetchRaw(`/secrets/${encodeURIComponent(name)}`, {
        method: "DELETE",
      });
      if (!res.ok) {
        const body = (await res.json().catch(() => ({}))) as {
          detail?: string;
        };
        throw new Error(
          body.detail ?? `Deleting the secret failed with status ${res.status}`,
        );
      }
    },
    onSuccess: () => reread(qc),
  });
}
