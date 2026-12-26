import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { plural } from "@/lib/values";
import { apiFetch } from "../client";

// Users (#3484, #3485): who has access, through which persona, and what
// gave it to them.

export interface PersonaName {
  name: string;
  display_name: string;
}

/** A persona that somebody has now. */
export interface HeldPersona extends PersonaName {
  external?: boolean;
  /** The roles that give it. */
  roles: string[];
  by_hand: boolean;
  added_by?: string;
  added_at?: string;
}

export type UserAccess = "has_persona" | "no_persona" | "no_access" | "not_signed_in" | "not_confirmed";

export interface AccessUser {
  /** What every route calls them. */
  email: string;
  /** The address to show. */
  address: string;
  first_name: string;
  last_name: string;
  aliases: string[];
  access: UserAccess;
  personas: HeldPersona[];
  roles: string[];
  roles_added: string[];
  no_access?: { by: string; at?: string };
  last_sign_in?: string;
  administrator: boolean;
  version: string;
}

export interface UserRole {
  role: string;
  /** The personas that list it. */
  gives: PersonaName[];
  /** The persona that comes before those it would give. */
  first?: PersonaName;
  automations: number;
  added_by?: string;
  added_at?: string;
}

export interface UserAddress {
  address: string;
  main: boolean;
  /** They signed in with it first, so it stays. */
  first: boolean;
  added_by?: string;
  added_at?: string;
  last_sign_in?: string;
  not_confirmed: boolean;
}

export interface UserPage extends AccessUser {
  /** Added by hand, and without effect. */
  not_counted: { persona: string; display_name: string; assigned_by: string; assigned_at?: string; why: "not_confirmed" | "deleted" | "external" }[];
  sign_in_roles: UserRole[];
  here_roles: UserRole[];
  addresses: UserAddress[];
  messages_to: string;
  messages_chosen: boolean;
  tools: { can: number; of: number };
  connections: { can: number; of: number };
  owns: { assets: number; automations: number; api_keys: number; calls_7d: number };
}

export interface Decider extends PersonaName {
  rule?: string;
}

/** One tool, connection or part of the portal: whether they can use it, and why. */
export interface UseLine {
  name: string;
  title: string;
  kind?: string;
  can: boolean;
  level?: string;
  by: Decider[];
  not: (Decider & { why: "no_rule" | "denies" | "external" | "off" })[];
  /** One persona allows the tool and only another its connection. */
  tool_by?: Decider[];
  connection?: string;
  connection_by?: Decider;
}

export interface UserUse {
  access: UserAccess;
  personas: HeldPersona[];
  tools: UseLine[];
  connections: UseLine[];
  portal: UseLine[];
}

export interface AccessChange {
  people: string[];
  add_personas?: string[];
  remove_personas?: string[];
  add_roles?: string[];
  remove_roles?: string[];
  /** true sets No access, false clears it. */
  no_access?: boolean;
}

export interface GainsAndLosses {
  gains: string[];
  loses: string[];
}

/** What a change would do, before it is made. */
export interface AccessCheck {
  /** Why it would be refused. */
  refused?: string;
  changes: number;
  external: number;
  no_access: number;
  not_confirmed: number;
  not_signed_in: number;
  makes_administrators: number;
  /** Only for one user. */
  effect?: {
    before: HeldPersona[];
    after: HeldPersona[];
    tools: GainsAndLosses;
    connections: GainsAndLosses;
    portal: GainsAndLosses;
    roles: { role: string; gives: PersonaName[]; first?: PersonaName; automations: string[] }[];
  };
}

export interface NewUser {
  email: string;
  first_name: string;
  last_name: string;
}

export interface KnownAddresses {
  new: string[];
  wrong: string[];
  already: { asked: string; user: AccessUser }[];
}

interface AddressMoves {
  shares: number;
  view_shares: number;
  site_grants: number;
  addresses: number;
  directory_entry: boolean;
}

export interface AddressAnswer {
  address: string;
  moves: AddressMoves;
  refused?: { code: string; detail?: string; alias?: { signed_in: boolean; held_by?: string; last_seen_at?: string } };
}

const PEOPLE = ["people"] as const;
const PATH = "/people";
const at = (email: string) => `${PATH}/${encodeURIComponent(email)}`;
const post = <T,>(path: string, body: unknown, headers?: Record<string, string>) => apiFetch<T>(path, { method: "POST", headers, body: JSON.stringify(body) });

const rows = { in: "users", id: (u: AccessUser) => u.email };

export const useUserList = (state: ListState) =>
  useServerList<AccessUser, { without_persona: number }>({ queryKey: [...PEOPLE, "users"], path: `${PATH}/list`, rows, state, admin: true });

/** One user, by any of their addresses. */
export const useUserPage = (email: string) => useQuery({ queryKey: [...PEOPLE, "page", email], queryFn: () => apiFetch<UserPage>(`${at(email)}/page`) });

export const useUserUse = (email: string) => useQuery({ queryKey: [...PEOPLE, "use", email], queryFn: () => apiFetch<UserUse>(`${at(email)}/use`) });

/** What a change would do. Nothing is asked while there is no change. */
export const useAccessCheck = (change: AccessChange | null) =>
  useQuery({ queryKey: [...PEOPLE, "check", change], queryFn: () => post<AccessCheck>(`${PATH}/access/check`, change), enabled: change !== null, staleTime: 0 });

/** Which of these addresses are new. */
export const useKnownAddresses = (emails: string[]) =>
  useQuery({ queryKey: [...PEOPLE, "known", emails], queryFn: () => post<KnownAddresses>(`${PATH}/known`, { emails }), enabled: emails.length > 0, staleTime: 0 });

/** What adding an address to somebody would move to them, or why it cannot be added. */
export const useAddressAnswer = (email: string, address: string) =>
  useQuery({ queryKey: [...PEOPLE, "address-check", email, address], queryFn: () => apiFetch<AddressAnswer>(`${at(email)}/addresses/check?address=${encodeURIComponent(address)}`), enabled: address !== "", staleTime: 0 });

/** Personas, keys and the lists of people all say who can do what. */
const STALE = [[...PEOPLE], ["personas"], ["api-keys"], ["users"], ["person-name"]];
function useRefresh() {
  const qc = useQueryClient();
  return () => STALE.forEach((queryKey) => void qc.invalidateQueries({ queryKey }));
}

/** Changes the access of one or of many. `said` tells what is so now. */
export function useChangeAccess(said: (users: AccessUser[]) => string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ change, version }: { change: AccessChange; version?: string }) =>
      post<{ changed: number; users: AccessUser[]; undo?: UndoTicket }>(`${PATH}/access`, change, version ? basedOn(version) : undefined),
    onSuccess: ({ users, undo }) => {
      toastWithUndo(said(users), undo && (() => undoChange(undo)), refresh);
      refresh();
    },
  });
}

/** Undo takes away only who is as they were added. */
const staysAdded = (n: number) => `${plural(n, "user")} ${n === 1 ? "stays" : "stay"}: changed since`;

export function useAddUsers(said: (added: AccessUser[]) => string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: { users: NewUser[]; personas: string[] }) => post<{ added: AccessUser[]; already: KnownAddresses["already"]; undo?: UndoTicket }>(`${PATH}/new`, body),
    onSuccess: ({ added, undo }) => {
      toastWithUndo(said(added), undo && (() => undoChange(undo)), refresh, undefined, staysAdded);
      refresh();
    },
  });
}

/** Adds an address of a user, takes one away, or makes one the main address. */
export function useChangeAddress(email: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ what, address }: { what: "add" | "remove" | "main"; address: string }) => {
      if (what === "add") return post<unknown>(`${at(email)}/addresses`, { address });
      if (what === "remove") return apiFetch<unknown>(`${at(email)}/addresses/${encodeURIComponent(address)}`, { method: "DELETE" });
      return apiFetch<unknown>(`${at(email)}/primary`, { method: "PUT", body: JSON.stringify({ address }) });
    },
    onSuccess: refresh,
  });
}

/** Users who were added and have never signed in, for the field that adds an address. */
export async function searchNeverSignedIn(text: string, signal: AbortSignal) {
  const asked = new URLSearchParams({ q: text, "f.last_sign_in": "never", per_page: "50", sort: "name" });
  const { users, total } = await apiFetch<{ users: AccessUser[]; total: number }>(`${PATH}/list?${asked}`, { signal });
  return { users, total };
}
