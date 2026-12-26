import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, bulk, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useListItem, useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// Keys (#3486): what a program signs in with. The value of a key is in the
// answer that made it, and nowhere else.

export interface KeyAccess {
  personas: { name: string; display_name: string }[];
  tools: number;
  tools_total: number;
  connections: number;
  connections_total: number;
  administrator?: boolean;
  /** Why it can use nothing. */
  nothing?: "no_persona" | "owner_no_persona" | "external_persona" | "owner_unknown" | "not_confirmed";
}

export type KeyState = "ended" | "owner_no_access" | "nothing" | "ends_soon" | "works";

export interface ApiKey {
  /** What the address and every route call it: its name. */
  id: string;
  name: string;
  /** The name to show. */
  label: string;
  description: string;
  belongs_to: "person" | "program";
  owner?: { email: string; first_name?: string; last_name?: string; no_access?: boolean };
  /** The address to ask, of a program's key. */
  contact?: string;
  /** What a program's key acts under. */
  address?: string;
  roles: string[];
  access: KeyAccess;
  state: KeyState;
  set_in: "portal" | "file";
  expires_at?: string;
  last_used_at?: string;
  use_known_since?: string;
  /** In the last 7 days. */
  calls: number;
  created_at?: string;
  created_by?: string;
  made_by_owner?: boolean;
  /** Its name is kept for something else now. It still works. */
  reserved_name?: boolean;
  /**
   * What somebody has to decide about it: a person's key that is refused until
   * it is confirmed, or a program's key from before v1.200.0 with a contact.
   */
  attention?: "unconfirmed" | "was_contact";
  attributes?: Record<string, string>;
  version?: string;
}

export interface OneKey extends ApiKey {
  place: ListPlace;
}

export interface KeyPersona {
  name: string;
  display_name: string;
  /** The role that gives only this persona. Without one a key cannot have it. */
  role?: string;
  access: KeyAccess;
}

/** What a key is asked to be. A program's key has a contact, a person's an owner. */
export interface KeyWishes {
  description: string;
  owner?: string;
  contact?: string;
  persona?: string;
  roles?: string[];
  ends?: string;
}

const KEYS = ["api-keys"] as const;
const PATH = "/api-keys";
const at = (name: string) => `${PATH}/${encodeURIComponent(name)}`;
const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
const rows = { in: "keys", id: (k: ApiKey) => k.name };

export const useKeys = (state: ListState) =>
  useServerList<ApiKey, { broken: number; attention: number; can_make: boolean }>({ queryKey: KEYS, path: `${PATH}/list`, rows, state, admin: true, people: ["made_by"] });

export const useKey = (state: ListState, open: OpenRow, list: ReturnType<typeof useKeys>) =>
  useListItem<OneKey, ApiKey>({ queryKey: KEYS, path: PATH, admin: true, state, open, list });

/** Reads one key again. */
export const readKey = (name: string) => apiFetch<OneKey>(at(name));

export const useKeyPersonas = () =>
  useQuery({ queryKey: [...KEYS, "personas"], queryFn: () => apiFetch<KeyPersona[]>(`${PATH}/personas`) });

/** What a key with this owner, persona or roles could do. Asked once there is something to ask about. */
export function useKeyPreview(ask: Pick<KeyWishes, "owner" | "persona" | "roles">) {
  const enabled = Boolean(ask.owner || ask.persona || ask.roles?.length);
  return useQuery({
    queryKey: [...KEYS, "preview", ask],
    queryFn: () => apiFetch<{ access: KeyAccess; owner?: ApiKey["owner"] }>(`${PATH}/preview`, { method: "POST", body: JSON.stringify(ask) }),
    enabled,
  });
}

/** Why a name cannot be used, or "". */
export function useKeyNameTaken(name: string) {
  const { data } = useQuery({
    queryKey: [...KEYS, "name", name],
    queryFn: () => apiFetch<{ available: boolean; reason?: string }>(`${PATH}/name-available?name=${encodeURIComponent(name)}`),
    enabled: name !== "",
  });
  return data && !data.available ? (data.reason ?? "There is a key with this name already.") : "";
}

interface Made {
  key: ApiKey;
  value: string;
}

/** The value of a key is not kept once the window that shows it is closed. */
const FORGETS = { gcTime: 0 };

function useRefresh() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: KEYS });
}

export function useMakeKey() {
  const refresh = useRefresh();
  return useMutation({
    ...FORGETS,
    mutationFn: (wish: KeyWishes & { name: string }) => apiFetch<Made>(PATH, { method: "POST", body: JSON.stringify(wish.ends ? { ...wish, time_zone: zone() } : wish) }),
    onSuccess: refresh,
  });
}

export function useChangeKey() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ key, wish }: { key: ApiKey; wish: Partial<KeyWishes> }) =>
      apiFetch<{ key: ApiKey; undo?: UndoTicket }>(at(key.name), { method: "PATCH", headers: basedOn(key.version), body: JSON.stringify(wish.ends ? { ...wish, time_zone: zone() } : wish) }),
    onSuccess: ({ undo }) => {
      toastWithUndo("The key is changed. It counts from its next request.", undo && (() => undoChange(undo)), refresh);
      refresh();
    },
  });
}

/** A new value for the same key. The old one stops at once. */
export function useReplaceKey() {
  const refresh = useRefresh();
  return useMutation({ ...FORGETS, mutationFn: (name: string) => apiFetch<Made>(`${at(name)}/replace`, { method: "POST" }), onSuccess: refresh });
}

/** Says that a key is right, which ends its attention. */
export function useConfirmKey() {
  const refresh = useRefresh();
  return useMutation({ mutationFn: (name: string) => apiFetch<{ key: ApiKey }>(`${at(name)}/confirm`, { method: "POST" }), onSuccess: refresh });
}

export function useDeleteKeys() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (names: string[]) => {
      if (names.length > 1) return bulk(`${PATH}/bulk`, "delete", names, undefined, apiFetch);
      await apiFetch(at(names[0]!), { method: "DELETE" });
      return { action: "delete", requested: 1, applied: names, skipped: [] };
    },
    onSuccess: refresh,
  });
}
