import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { basedOn, bulk, toastWithUndo, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch, apiFetchRaw } from "../client";
import type { CurrentCode, Secret, SecretInput, SecretKind, SecretList } from "../types";

// Stored secrets (#2051, #3488, #3489). No answer holds a value.

/** The first of them that holds. */
export type SecretState = "not_stored" | "waiting" | "refused" | "cannot_use" | "ran_out" | "runs_out_soon" | "not_used" | "works";

/** The first three, and how many there are. */
export interface Named {
  names: string[];
  total: number;
}

export interface SecretReason {
  /** Goes on after the name of what cannot use it. */
  text: string;
  why?: string;
}

export interface SecretRow extends Omit<Secret, "totp"> {
  totp?: Secret["totp"];
  state: SecretState;
  /** The text that a request names it by. */
  placeholder: string;
  /** Missing for a value entered before the platform kept the day. */
  value_set_at?: string;
  value_set_by?: string;
  /** The last day it works. */
  value_ends_on?: string;
  last_used_at?: string;
  use_known_since?: string;
  used_by: Named & { connections: number; automations: number; applications: number; bot_checks: number };
  refused_by: Named;
  cannot_use: Named;
  projects: { id: string; name: string; reasons: { text: string }[] }[];
  /** The application it belongs to, and how many people saved their own. */
  application?: string;
  people?: number;
  href?: string;
  version?: string;
}

export interface SecretUse {
  kind: "connection" | "automation" | "application" | "bot_check";
  id: string;
  name: string;
  href?: string;
  cannot: SecretReason[];
  /** The service refused the value there is. */
  refused?: boolean;
}

export interface SecretDestination {
  name: string;
  label: string;
  /** false: no connection has the name. */
  exists: boolean;
  /** A use of the platform itself, and not a connection. */
  use?: boolean;
  kind?: string;
  address?: string;
  href?: string;
  status?: "signs_in" | "waits" | "refused" | "cannot_use" | "automations_send" | "in_use";
}

export interface SecretDetails extends SecretRow {
  uses: SecretUse[];
  sent_to: SecretDestination[];
  persona_names: string[];
  /** Bot checks need it for every visitor. */
  cannot_be_limited: boolean;
  calls_7d: number;
  /** Connections that read it once and hold it: all their calls count. */
  calls_on: string[];
  can_store: boolean;
  place?: ListPlace;
}

interface ListFacts {
  can_store: boolean;
  waiting: number;
  not_stored: number;
  /** What does not work because of them. */
  stopped: Named;
}

const KEY = ["secrets"] as const;
const PATH = "/secrets";
const at = (name: string) => `${PATH}/${encodeURIComponent(name)}`;
const rows = { in: "secrets", id: (s: SecretRow) => s.name };

/** The secrets are read again, and the connections and projects that may name one. */
function reread(qc: QueryClient) {
  for (const queryKey of [KEY, ["connection-instances"], ["connections"], ["projects"]]) void qc.invalidateQueries({ queryKey });
}

export const useSecretList = (state: ListState) => useServerList<SecretRow, ListFacts>({ queryKey: [...KEY, "list"], path: `${PATH}/list`, rows, state, admin: true });

/** Every stored secret, for a field that names one. */
export const useSecrets = (enabled = true) => useQuery({ queryKey: KEY, queryFn: () => apiFetch<SecretList>(PATH), enabled });

export const readSecret = (name: string) => apiFetch<SecretDetails>(`${at(name)}/details`);
export const useSecretDetails = (name: string, enabled = true) => useQuery({ queryKey: [...KEY, "one", name], queryFn: () => readSecret(name), enabled });

/** Why a new secret cannot have this name, or undefined. */
export function useSecretNameTaken(name: string): string | undefined {
  const { data } = useQuery({
    queryKey: [...KEY, "name", name],
    queryFn: () => apiFetch<{ available: boolean; reason?: string }>(`${PATH}/name-available?${new URLSearchParams({ name })}`),
    enabled: name !== "",
  });
  return data?.available === false ? data.reason : undefined;
}

/** Reads the code of the moment. It is recorded, so only when somebody asks. */
export const useReadCode = () => useMutation({ gcTime: 0, mutationFn: (name: string) => apiFetch<CurrentCode>(`${at(name)}/code`) });

/** Creates a secret or changes it. */
export function usePutSecret() {
  const qc = useQueryClient();
  return useMutation({
    gcTime: 0,
    mutationFn: ({ name, body }: { name: string; body: SecretInput }) => apiFetch<Secret>(at(name), { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => reread(qc),
  });
}

export interface NewSecretInput extends SecretInput {
  name: string;
  value_ends_on?: string;
}

/** Makes a secret. A name that somebody else saved meanwhile is refused. */
export function useNewSecret() {
  const qc = useQueryClient();
  return useMutation({
    gcTime: 0,
    mutationFn: ({ name, ...body }: NewSecretInput) => apiFetch<Secret>(at(name), { method: "PUT", headers: basedOn("0"), body: JSON.stringify(body) }),
    onSuccess: () => reread(qc),
  });
}

export interface SecretValueInput {
  kind: SecretKind;
  value: string;
  value_ends_on?: string;
}

/** Enters the value, or replaces the one there is. The value is not kept here either. */
export function useEnterValue(name: string) {
  const qc = useQueryClient();
  return useMutation({
    gcTime: 0,
    mutationFn: (body: SecretValueInput) => apiFetch<SecretDetails>(`${at(name)}/value`, { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: () => reread(qc),
  });
}

export type SecretChange = Partial<Pick<SecretRow, "description" | "allow_connections" | "allow_personas" | "value_ends_on">>;

/** Changes one part of a secret. `said` is what the message says of the outcome. */
export function useChangeSecret(name: string, said: (now: SecretDetails) => string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ version, change }: { version?: string; change: SecretChange }) =>
      apiFetch<SecretDetails & { undo?: UndoTicket }>(at(name), { method: "PATCH", headers: version ? basedOn(version) : undefined, body: JSON.stringify(change) }),
    onSuccess: ({ undo, ...now }) => {
      toastWithUndo(said(now), undo && (() => undoChange(undo)), () => reread(qc));
      reread(qc);
    },
  });
}

async function deleteOne(name: string): Promise<BulkResult> {
  const res = await apiFetchRaw(at(name), { method: "DELETE" });
  if (!res.ok) {
    const { detail } = (await res.json().catch(() => ({}))) as { detail?: string };
    throw new Error(detail ?? `the server answered ${res.status}`);
  }
  return { action: "delete", requested: 1, applied: [name], skipped: [] };
}

export function useDeleteSecrets() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (names: string[]) => (names.length === 1 ? deleteOne(names[0]!) : bulk(`${PATH}/bulk`, "delete", names, undefined, apiFetch)),
    onSuccess: () => reread(qc),
  });
}
