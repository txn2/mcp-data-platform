import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import { CONNECTIONS, connectionPath, useConnectionsChanged, type ListedConnection } from "./connectionList";

// The page of one connection (#3462): what uses it, its settings, its sign-in
// and the operations of an API that only read.

type Named = Pick<ListedConnection, "kind" | "name">;

const oauthPath = ({ kind, name }: Named) => `/connections/${kind}/${encodeURIComponent(name)}`;
const about = ({ kind, name }: Named, part: string) => [...CONNECTIONS, "one", kind, name, part] as const;

export type UseKind = "automation" | "endpoint" | "handler" | "prompt" | "webhook_source" | "table" | "enrichment_rule" | "application";

export interface ConnectionUse {
  kind: UseKind;
  id: string;
  name: string;
  /** Its page, where it has one. */
  href?: string;
  operations: string[];
  reads?: boolean;
  writes?: boolean;
}

export interface ConnectionUses {
  data: ConnectionUse[];
  /** Everything that uses it, with the ones this reader may not see. */
  total: number;
  hidden: number;
}

/** What fails when the connection is gone. */
export const useConnectionUses = (connection: Named, enabled = true) =>
  useQuery({ queryKey: about(connection, "uses"), queryFn: () => apiFetch<ConnectionUses>(`${connectionPath(connection.kind, connection.name)}/uses`), enabled });

export interface ConnectionSettings {
  config?: Record<string, unknown>;
  description?: string;
  /** Whether the records of its calls keep what was sent, and when that was changed. */
  call_arguments?: { kept: boolean; changes: { kept: boolean; by?: string; at: string }[] };
}

/** The answer leaves the settings out where a connection has none. */
const withConfig = <T extends { config?: Record<string, unknown> }>(c: T) => ({ ...c, config: c.config ?? {} });

/** The settings, with a mark in place of each secret. The ones of the configuration file are only in the list of everything that is served. */
export const useConnectionSettings = ({ kind, name }: Named) =>
  useQuery({
    queryKey: ["connection-instances", "effective"],
    queryFn: () => apiFetch<(Partial<ConnectionSettings> & Named)[]>("/connection-instances/effective"),
    select: (all) => all.filter((c) => c.kind === kind && c.name === name).map(withConfig)[0],
  });

export function useRemoveUnused(connection: Named) {
  const changed = useConnectionsChanged();
  return useMutation({
    mutationFn: (version?: string) => apiFetch<unknown>(`${connectionPath(connection.kind, connection.name)}/remove-unused`, { method: "POST", headers: basedOn(version) }),
    onSettled: () => changed(),
  });
}

export type SignInEventKind = "signed_in" | "renewed" | "failed" | "ended" | "other";

export interface SignInEvent {
  id: string;
  type: string;
  kind: SignInEventKind;
  at: string;
  /** The first of several in a row. */
  since?: string;
  count: number;
  by?: string;
  service?: string;
  reason?: string;
}

export interface SignInHistory {
  items: SignInEvent[];
  total: number;
  /** false: there is more than was read. */
  whole: boolean;
}

export const useSignInHistory = (connection: Named, enabled = true) =>
  useQuery({ queryKey: about(connection, "history"), queryFn: () => apiFetch<SignInHistory>(`${oauthPath(connection)}/sign-in-history?per_page=100`), enabled });

export interface OAuthRegistration {
  method?: "registered" | "metadata_document";
  issuer?: string;
  client_id?: string;
  registered_at?: string;
  registered_by?: string;
  secret_expires_at?: string;
  needs_registration?: boolean;
}

/** How the portal is known at the service. */
export const useOAuthClient = (connection: Named, enabled = true) =>
  useQuery({ queryKey: about(connection, "client"), queryFn: () => apiFetch<{ registration?: OAuthRegistration | null; pkce_off?: boolean }>(`${oauthPath(connection)}/oauth-status`), enabled });

/** Where a person goes to sign in. The service sends them back to `return_url`. */
export const startSignIn = (connection: Named, body: { return_url?: string; own_window?: boolean; again?: string }) =>
  apiFetch<{ authorization_url: string }>(`${oauthPath(connection)}/oauth-start`, { method: "POST", body: JSON.stringify(body) });

export function useRenewSignIn(connection: Named) {
  const changed = useConnectionsChanged();
  return useMutation({ mutationFn: () => apiFetch<unknown>(`${oauthPath(connection)}/reacquire-oauth`, { method: "POST" }), onSettled: () => changed() });
}

export function useRegisterAgain(connection: Named) {
  const changed = useConnectionsChanged();
  return useMutation({ mutationFn: () => apiFetch<OAuthRegistration>(`${oauthPath(connection)}/register-oauth`, { method: "POST" }), onSettled: () => changed() });
}

export interface ToolsRead {
  healthy: boolean;
  tools?: string[];
  added?: string[];
  removed?: string[];
  error?: string;
}

/** Asks an MCP server for its tools again. One that does not answer says so with 503. */
export function useReadTools(name: string) {
  const qc = useQueryClient();
  const changed = useConnectionsChanged();
  return useMutation({
    mutationFn: () => apiFetch<ToolsRead>(`/gateway/connections/${encodeURIComponent(name)}/refresh`, { method: "POST" }),
    onSettled: () => Promise.all([changed(), qc.invalidateQueries({ queryKey: ["tools"] })]),
  });
}

export interface CalledPath {
  method: string;
  path: string;
  calls: number;
  /** The API description has it. */
  described: boolean;
  /** It is marked as only reading already. */
  marked: boolean;
}

export interface ReadMark {
  method: string;
  path: string;
  added_by: string;
  added_at: string;
  calls: number;
  /** The API description does not have it any more. */
  gone: boolean;
}

/** The paths that were called in a way that can change data, and the operations marked as only reading. */
export interface CalledPaths {
  items: CalledPath[];
  more: boolean;
  marks: ReadMark[];
}

export const useCalledPaths = (connection: Named, enabled = true) =>
  useQuery({ queryKey: about(connection, "paths"), queryFn: () => apiFetch<CalledPaths>(`${oauthPath(connection)}/calls/paths?days=30`), enabled });
