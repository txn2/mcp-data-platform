import { useMutation, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useListItem, useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// The programs that sign people in through the platform's own OAuth server
// (#2958, #3487). A client's secret is in the answer to its registration and to
// a new secret, and nowhere else.

export interface OAuthClient {
  /** What the address and every route call it: its client ID. */
  id: string;
  client_id: string;
  name: string;
  redirect_uris: string[];
  source: "portal" | "configuration" | "removed_configuration" | "registered_itself";
  state: "works" | "revoked";
  /** Signed in through it now. */
  people: number;
  /** The last sign-in, or the last renewal of one. */
  last_used_at?: string;
  added_at: string;
  added_by?: string;
  revoked_at?: string;
  revoked_by?: string;
  version: string;
}

export interface OneClient extends OAuthClient {
  place: ListPlace;
}

export interface OAuthClientSecret {
  client_id: string;
  name: string;
  client_secret: string;
}

export interface OAuthClientInput {
  name: string;
  redirect_uris: string[];
}

const CLIENTS = ["oauth-clients"] as const;
const PATH = "/oauth-clients";
const at = (id: string) => `${PATH}/${encodeURIComponent(id)}`;
const rows = { in: "clients", id: (c: OAuthClient) => c.client_id };

export const useOAuthClients = (state: ListState) =>
  useServerList<OAuthClient, { enabled: boolean }>({ queryKey: CLIENTS, path: `${PATH}/list`, rows, state, admin: true });

export const useOAuthClient = (state: ListState, open: OpenRow, list: ReturnType<typeof useOAuthClients>) =>
  useListItem<OneClient, OAuthClient>({ queryKey: CLIENTS, path: PATH, admin: true, state, open, list });

/** Reads one client again. */
export const readClient = (id: string) => apiFetch<OneClient>(at(id));

function useRefresh() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: CLIENTS });
}

/** The secret is not kept once the window that shows it is closed. */
const FORGETS = { gcTime: 0 };

export function useRegisterClient() {
  const refresh = useRefresh();
  return useMutation({ ...FORGETS, mutationFn: (body: OAuthClientInput) => apiFetch<OAuthClientSecret>(PATH, { method: "POST", body: JSON.stringify(body) }), onSuccess: refresh });
}

export function useChangeClient() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ client, ...body }: OAuthClientInput & { client: OAuthClient }) =>
      apiFetch<{ undo?: UndoTicket }>(at(client.client_id), { method: "PUT", headers: basedOn(client.version), body: JSON.stringify(body) }),
    onSuccess: ({ undo }) => {
      toastWithUndo("The client is changed. It counts from the next sign-in.", undo && (() => undoChange(undo)), refresh);
      refresh();
    },
  });
}

export const useNewOAuthSecret = () =>
  useMutation({ ...FORGETS, mutationFn: (id: string) => apiFetch<OAuthClientSecret>(`${at(id)}/secret`, { method: "POST" }) });

export function useRevokeOAuthClient() {
  const refresh = useRefresh();
  return useMutation({ mutationFn: (id: string) => apiFetch(at(id), { method: "DELETE" }), onSuccess: refresh });
}
