import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The programs that sign people in through the platform's OAuth server (#2958).

export interface OAuthClient {
  client_id: string;
  name: string;
  redirect_uris: string[];
  /** Where it came from: only one registered in the portal is changed here, and one the configuration file names is read-only. */
  source: "portal" | "configuration" | "removed_configuration" | "registered_itself";
  added_at: string;
  added_by?: string;
  revoked_at?: string;
  revoked_by?: string;
}

/** A client with the secret it was just given, which is answered once. */
export interface OAuthClientSecret extends OAuthClient {
  client_secret: string;
}

export interface OAuthClientInput {
  name: string;
  redirect_uris: string[];
}

const KEY = ["oauth-clients"] as const;
const one = (id: string) => `/oauth-clients/${encodeURIComponent(id)}`;

export function useOAuthClients() {
  return useQuery({ queryKey: KEY, queryFn: () => apiFetch<{ enabled: boolean; clients: OAuthClient[] }>("/oauth-clients") });
}

function useChange<A, R>(send: (a: A) => Promise<R>, keep?: 0) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: send, gcTime: keep, onSuccess: () => void qc.invalidateQueries({ queryKey: KEY }) });
}

/** Registers a client, or changes the one named by id. A secret is in the answer to a registration alone. */
export function useSaveOAuthClient(id?: string) {
  return useChange(
    (body: OAuthClientInput) =>
      apiFetch<OAuthClient & Partial<OAuthClientSecret>>(id ? one(id) : "/oauth-clients", { method: id ? "PUT" : "POST", body: JSON.stringify(body) }),
    0,
  );
}

export function useNewOAuthSecret() {
  return useChange((id: string) => apiFetch<OAuthClientSecret>(`${one(id)}/secret`, { method: "POST" }), 0);
}

export function useRevokeOAuthClient() {
  return useChange((id: string) => apiFetch<OAuthClient>(one(id), { method: "DELETE" }));
}
