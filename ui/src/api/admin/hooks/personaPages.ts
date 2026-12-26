import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { PortalAccess } from "@/lib/portalAccess";
import { apiFetch } from "../client";
import type { APIRouteRule, EffectiveAccess, PersonaCreateRequest, PersonaReferences } from "../types";
import type { AccessRole, PersonaRef } from "./personaRoles";
import type { ToolRow } from "./tools";
import type { GainsAndLosses } from "./users";

// Personas (#3479 to #3483): what a group of people and their assistants can
// use, who has it, and what a change of it does.

export type PersonaFor = "internal" | "external" | "program";

export interface PersonaUse {
  tools: number;
  tools_total: number;
  connections: number;
  connections_total: number;
}

export interface PersonaRow extends PersonaRef {
  description: string;
  for: PersonaFor;
  roles: string[];
  set_in: "portal" | "file" | "both";
  administrator: boolean;
  /** Have it now. */
  people: number;
  /** Have no other one. */
  only: number;
  by_hand: number;
  api_keys: number;
  use: PersonaUse;
  /** Missing where the configuration file sets it. */
  changed_at?: string;
  changed_by?: string;
  version: string;
  /** Why it cannot be deleted. */
  not_deletable?: string;
}

interface PersonasAnswer {
  /** Without a database only the configuration file can change them. */
  editable: boolean;
  /** Somebody with several has all of them at once. */
  combined: boolean;
}

export interface GivenBy extends AccessRole {
  /** Have the role and get another persona, which comes first. */
  other_first: number;
}

export type TextMode = "add" | "replace";

export interface PersonaText {
  mode: TextMode;
  text: string;
  /** What the platform itself says. */
  platform: string;
  /** What an assistant reads in the end. */
  read: string;
}

export interface PersonaRules {
  allow_tools: string[];
  deny_tools: string[];
  allow_connections: string[];
  deny_connections: string[];
}

export interface PersonaPage extends PersonaRow, PersonasAnswer {
  rank: { position: number; of: number };
  order: PersonaRef[];
  given_by: GivenBy[];
  mapped: GivenBy[];
  texts: { description: PersonaText; instructions: PersonaText };
  /** Its rules, as they are stored. A list without entries can be missing. */
  persona: PersonaCreateRequest;
  references: PersonaReferences;
}

/** The parts of a persona. Each is saved whole. */
export interface PersonaParts {
  about?: { display_name: string; description: string; for: PersonaFor };
  roles?: string[];
  /** The one before it, empty for the first place. */
  order?: { after: string };
  description?: { mode: TextMode; text: string };
  instructions?: { mode: TextMode; text: string };
  rules?: PersonaRules;
  api_routes?: APIRouteRule[];
  portal?: { portal: PortalAccess; sharing: boolean; messages: boolean };
}

/** Somebody a change concerns. The name is the address when nobody gave one. */
export interface Concerned {
  email: string;
  name: string;
}

/** Who gets and who loses the persona: how many, and the first five by name. */
export interface WhoChanges {
  gain: number;
  gain_first: Concerned[];
  lose: number;
  lose_first: Concerned[];
}

export interface PersonaEffect extends WhoChanges {
  refused?: string;
  people: number;
  by_hand: number;
  administrators_now: number;
  administrators_after: number;
  given_by: GivenBy[];
  use: PersonaUse;
  tools: GainsAndLosses;
  connections: GainsAndLosses;
  before_administrator: PersonaRef[];
  renumbered: PersonaRef[];
  from_file: PersonaRef[];
}

export interface PersonaRemoval extends WhoChanges {
  /** The configuration file has it too, and counts again. */
  to_file: boolean;
  people: number;
  no_other: number;
  by_hand: number;
  roles_gone: string[];
  roles_back: string[];
  references: PersonaReferences;
  refused?: string;
  /** For whom it is afterwards. */
  for?: PersonaFor;
}

export interface PersonaMember {
  email: string;
  first_name?: string;
  last_name?: string;
  /** The roles that give it. */
  roles: string[];
  by_hand?: { assigned_by: string; assigned_at?: string };
  also: PersonaRef[];
  /** Added by hand, with an address that the sign-in does not confirm, when false. */
  counted: boolean;
  /** What they have when it is taken away. */
  instead: PersonaRef[];
  not_removable?: string;
  version: string;
}

export interface ComparedPersona extends PersonaRow {
  tools: string[];
  connections: string[];
  portal: PortalAccess;
  sharing: boolean;
  messages: boolean;
  api_rules: number;
  own_description: boolean;
  own_instructions: boolean;
  rank: { position: number; of: number };
}

export interface NewPersona {
  name: string;
  display_name: string;
  description: string;
  for: PersonaFor;
  from?: string;
  roles: string[];
}

const PERSONAS = ["personas"] as const;
const PATH = "/personas";
const at = (name: string) => `${PATH}/${encodeURIComponent(name)}`;
const post = <T,>(path: string, body: unknown) => apiFetch<T>(path, { method: "POST", body: JSON.stringify(body) });

/** People, keys and users all say what a persona gives. */
const STALE = [[...PERSONAS], ["people"], ["api-keys"], ["users"], ["secrets"], ["tools"]];
function useRefresh() {
  const qc = useQueryClient();
  return () => Promise.all(STALE.map((queryKey) => qc.invalidateQueries({ queryKey })));
}

const rows = { in: "personas", id: (p: PersonaRow) => p.name };
export const usePersonaList = (state: ListState) =>
  useServerList<PersonaRow, PersonasAnswer>({ queryKey: [...PERSONAS, "list"], path: `${PATH}/list`, rows, state, admin: true, people: ["changed_by"] });

export const readPersonaPage = (name: string) => apiFetch<PersonaPage>(`${at(name)}/page`);
export const usePersonaPage = (name: string) => useQuery({ queryKey: [...PERSONAS, "page", name], queryFn: () => readPersonaPage(name) });

/** What a change would do. Nothing is asked while there is no change. */
export const usePersonaEffect = (name: string, parts: PersonaParts | null) =>
  useQuery({ queryKey: [...PERSONAS, "check", name, parts], queryFn: () => post<PersonaEffect>(`${at(name)}/check`, parts), enabled: parts !== null, staleTime: 0 });

export const usePersonaRemoval = (name: string) => useQuery({ queryKey: [...PERSONAS, "removal", name], queryFn: () => apiFetch<PersonaRemoval>(`${at(name)}/removal`), staleTime: 0 });

export const useComparison = (a: string, b: string) =>
  useQuery({ queryKey: [...PERSONAS, "compare", a, b], queryFn: () => apiFetch<{ a: ComparedPersona; b: ComparedPersona }>(`${PATH}/compare?${new URLSearchParams({ a, b })}`), enabled: Boolean(a && b) });

export interface NameAnswer {
  available: boolean;
  reason?: string;
  /** What a deleted persona of this name left behind. The new one has it at once. */
  references?: PersonaReferences;
}

export const useNameAvailable = (name: string) =>
  useQuery({ queryKey: [...PERSONAS, "name", name], queryFn: () => apiFetch<NameAnswer>(`${PATH}/name-available?${new URLSearchParams({ name })}`), enabled: name !== "", staleTime: 0 });

/** Saves parts of a persona, and offers Undo. `said` tells what is so now. */
export function useSavePersona(name: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ parts, version }: { parts: PersonaParts; version: string; said: (now: PersonaPage) => string }) =>
      apiFetch<PersonaPage & { undo?: UndoTicket }>(at(name), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(parts) }),
    onSuccess: ({ undo, ...now }, { said }) => {
      toastWithUndo(said(now), undo && (() => undoChange(undo)), () => void refresh());
      // The page is up to date before the form says that it is saved.
      return refresh();
    },
  });
}

export function useCreatePersona() {
  const refresh = useRefresh();
  return useMutation({ mutationFn: (body: NewPersona) => post<PersonaPage>(`${PATH}/new`, body), onSuccess: refresh });
}

/** Deletes it, or lets the version of the configuration file count again. */
export function useRemovePersona() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ name, version }: { name: string; version: string }) => apiFetch<unknown>(`${at(name)}?confirm=true`, { method: "DELETE", headers: basedOn(version) }),
    onSuccess: refresh,
  });
}

const memberRows = { in: "members", id: (m: PersonaMember) => m.email };
export const useMembers = (name: string, state: ListState, perPage: number) =>
  useServerList<PersonaMember, { people: number; addable: boolean }>({ queryKey: [...PERSONAS, "members", name], path: `${at(name)}/members`, rows: memberRows, state, admin: true, perPage });

/** Which of these addresses were added by hand already. Those who have it by a role alone are not among them. */
export const useAddedByHand = (name: string, among: string[]) =>
  useQuery({
    queryKey: [...PERSONAS, "members", name, "added", among],
    queryFn: () => apiFetch<{ added: string[] }>(`${at(name)}/members?${new URLSearchParams([["per_page", "1"], ...among.map((e) => ["among", e])])}`).then((a) => a.added),
    enabled: among.length > 0,
    placeholderData: keepPreviousData,
  });

/** Adds people by hand, or takes one of them out. */
export function useChangeMembers(name: string, said: (members: PersonaMember[]) => string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (change: { add: string[] } | { remove: string }) =>
      "add" in change
        ? post<{ members: PersonaMember[]; undo?: UndoTicket }>(`${at(name)}/members`, { people: change.add })
        : apiFetch<{ members: PersonaMember[]; undo?: UndoTicket }>(`${at(name)}/members/${encodeURIComponent(change.remove)}`, { method: "DELETE" }),
    onSuccess: ({ members, undo }) => {
      toastWithUndo(said(members), undo && (() => undoChange(undo)), () => void refresh());
      void refresh();
    },
  });
}

/** What a persona lets its people reach, decided by the server. */
export const usePersonaReport = (persona: PersonaCreateRequest) =>
  useQuery({ queryKey: [...PERSONAS, "report", persona], queryFn: () => post<EffectiveAccess>(`${PATH}/effective-access`, persona) });

const TOOLS_A_PAGE = 200;
/** Every tool with its name and with what it says about itself. */
export const useAllTools = () =>
  useQuery({
    queryKey: ["tools", "every"],
    queryFn: async () => {
      const page = (n: number) => apiFetch<{ items: ToolRow[]; total: number }>(`/tools/list?sort=title&per_page=${TOOLS_A_PAGE}&page=${n}`);
      const first = await page(1);
      const more = Math.ceil(first.total / TOOLS_A_PAGE) - 1;
      const rest = await Promise.all(Array.from({ length: Math.max(0, more) }, (_, i) => page(i + 2)));
      return [first, ...rest].flatMap((a) => a.items);
    },
    staleTime: 60_000,
  });

export interface FolderGrant {
  id: string;
  folder: string;
  created_by: string;
}

/** The folders in Global that its people can write to. */
export const useFolderGrants = (persona: string) =>
  useQuery({ queryKey: ["resources", "folder-grants", persona], queryFn: () => apiFetch<{ grants: FolderGrant[] | null }>(`/resources/folder-grants?${new URLSearchParams({ persona })}`).then((a) => a.grants ?? []) });
