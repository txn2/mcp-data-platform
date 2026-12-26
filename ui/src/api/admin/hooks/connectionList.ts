import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { bulk } from "@/api/changes";
import { useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";

// The connections with how each one stands (#3461, #3462): what is wrong with
// it, when it last answered, and trying it now.

export type ConnectionKind = "trino" | "s3" | "mcp" | "api" | "graphql" | "appdb";

/** From the worst to the best, as the server puts them. */
export type ConnectionState =
  | "waiting" | "down" | "refused" | "sign_in" | "not_renewed" | "no_schema"
  | "trouble" | "no_description" | "sign_in_unknown" | "unknown" | "works";

export interface ConnectionProblem {
  state: ConnectionState;
  /** What the other system said, or one of a few words such as "never" and "http_503". For "trouble" it is "warning" or "critical". */
  reason?: string;
  since?: string;
}

export interface ConnectionTest {
  at: string;
  ok: boolean;
  /** It answered, and did not accept the key or password. */
  refused?: boolean;
  detail?: string;
  error?: string;
  by?: string;
}

export interface ConnectionSignIn {
  state: "ok" | "never" | "ended" | "not_renewed" | "unknown";
  reason?: string;
  /** The host of the service that keeps the sign-in. */
  service?: string;
  by?: string;
  at?: string;
  changed_at?: string;
  renewed_at?: string;
  /** Missing where the service does not say. */
  ends_at?: string;
  ends_soon?: boolean;
  /** false: it ends with `ends_at`, and somebody has to sign in again. */
  renews: boolean;
}

export interface ListedConnection {
  /** "mcp/chat" */
  id: string;
  kind: ConnectionKind;
  name: string;
  description?: string;
  address?: string;
  state: ConnectionState;
  problems: ConnectionProblem[];
  needs_attention: boolean;
  last_answer_at?: string;
  last_test?: ConnectionTest;
  /** The stored secrets that have no value yet. */
  waiting_for?: string[];
  sign_in?: ConnectionSignIn | null;
  /** The last health check of an application database. Missing without a recent one. */
  database?: { status: "healthy" | "warning" | "critical"; checked_at: string };
  tools: number;
  projects?: { id: string; name: string }[];
  set_in: "file" | "portal" | "system";
  added_by?: string;
  updated_at?: string;
  can_change: boolean;
  version?: string;
  default?: boolean;
}

export interface OneConnection extends ListedConnection {
  place?: ListPlace;
  /** Settings that are stored and that its kind does not read. */
  unused?: string[];
  /** Settings that were saved with more than a save takes now. `most` is the limit in words. */
  over_limit?: { key: string; label: string; most: string }[];
}

interface ListFacts {
  need_attention: number;
  sign_ins_known: boolean;
  has_database: boolean;
}

export const CONNECTIONS = ["connections"] as const;
const PATH = "/connection-instances";

export const connectionPath = (kind: string, name: string) => `${PATH}/${kind}/${encodeURIComponent(name)}`;

/** The attribute filters of a list are told beside the others: `attr=<group>.<attribute>:is:<value>`. */
const withAttributes = (path: string, terms: string[]) => (terms.length ? `${path}?${new URLSearchParams(terms.map((t) => ["attr", t]))}` : path);

export const useConnections = (state: ListState, attributes: string[]) =>
  useServerList<ListedConnection, ListFacts>({ queryKey: CONNECTIONS, path: withAttributes(`${PATH}/list`, attributes), state, admin: true, people: ["added_by"] });

/** How one connection stands, and where it is in a list. */
export function useConnection(kind: string, name: string) {
  return useQuery({
    queryKey: [...CONNECTIONS, "one", kind, name],
    queryFn: () => apiFetch<OneConnection>(`${connectionPath(kind, name)}/state`),
  });
}

/** Everything that shows how a connection stands is read again. */
export function useConnectionsChanged() {
  const qc = useQueryClient();
  return () => Promise.all([CONNECTIONS, ["connection-instances"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

export interface TestAnswer {
  ok: boolean;
  refused?: boolean;
  detail?: string;
  error?: string;
}

/** A connection that does not answer is an answer too: the server sends it with 503. */
async function testConnection(kind: string, name: string): Promise<TestAnswer> {
  try {
    return await apiFetch<TestAnswer>(`${connectionPath(kind, name)}/test`, { method: "POST" });
  } catch (error) {
    const body = (error as { body?: Partial<TestAnswer> }).body;
    if (typeof body?.ok === "boolean") return body as TestAnswer;
    throw error;
  }
}

export function useTestConnection() {
  const changed = useConnectionsChanged();
  return useMutation({ mutationFn: ({ kind, name }: Pick<ListedConnection, "kind" | "name">) => testConnection(kind, name), onSettled: () => changed() });
}

export function useTestConnections() {
  const changed = useConnectionsChanged();
  return useMutation({ mutationFn: (ids: string[]) => bulk(`${PATH}/bulk`, "test", ids, undefined, apiFetch), onSettled: () => changed() });
}

export function useDeleteConnection() {
  const changed = useConnectionsChanged();
  return useMutation({
    mutationFn: ({ kind, name }: Pick<ListedConnection, "kind" | "name">) => apiFetch<void>(connectionPath(kind, name), { method: "DELETE" }),
    onSettled: () => changed(),
  });
}

/** The connections of one kind, to choose from. */
export const useConnectionsOfKind = (kind: ConnectionKind, enabled = true) =>
  useQuery({
    queryKey: [...CONNECTIONS, "of-kind", kind],
    queryFn: () => apiFetch<{ items: ListedConnection[] | null }>(`${PATH}/list?${new URLSearchParams([["f.kind", kind], ["sort", "name"], ["per_page", "200"]])}`).then((a) => a.items ?? []),
    enabled,
  });
