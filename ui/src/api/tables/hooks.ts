import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@/stores/auth";
import { applyCsrfHeader } from "@/api/csrf";
import { withSession } from "@/lib/desktopApp";
import type {
  TableConnectionList,
  TableRegistration,
  TableRegistrationList,
  TableSourceKind,
} from "./types";

// TableApiError carries the status alongside the message so a caller can tell
// "you cannot reach this connection" (403) from "that name is taken" (409).
//
// type is the RFC 9457 problem type. It is "about:blank" for most refusals and
// names the problem for the ones a surface offers a next step on, which is
// what lets a control be keyed off the refusal rather than off its prose.
export class TableApiError extends Error {
  constructor(
    public status: number,
    public detail: string,
    public type: string = "about:blank",
  ) {
    super(detail);
    this.name = "TableApiError";
  }
}

// tableHeaders builds the request headers: the API key when that is how this
// session authenticates, a content type for anything carrying a body, and the
// CSRF token a cookie-authenticated mutation needs.
function tableHeaders(init?: RequestInit): Record<string, string> {
  const { apiKey, authMethod } = useAuthStore.getState();
  const headers: Record<string, string> = { ...(init?.headers as Record<string, string>) };
  if (authMethod === "apikey" && apiKey) {
    headers["X-API-Key"] = apiKey;
  }
  if (init?.method && init.method !== "GET") {
    headers["Content-Type"] = headers["Content-Type"] ?? "application/json";
  }
  applyCsrfHeader(headers, init?.method);
  return headers;
}

// tableError turns a refusal into the error a caller renders. The platform's
// refusals name what to do next, so the detail is carried through as written.
async function tableError(res: Response): Promise<TableApiError> {
  if (res.status === 401) {
    useAuthStore.getState().expireSession();
  }
  const body = await res.json().catch(() => ({ detail: res.statusText }));
  return new TableApiError(res.status, body.detail || body.error || res.statusText, body.type);
}

// tableFetch talks to the table routes, which live beside the resources and
// portal APIs rather than under either, so the path is absolute.
export async function tableFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await withSession(() => fetch(path, { ...init, headers: tableHeaders(init), credentials: "include" }));
  if (!res.ok) {
    throw await tableError(res);
  }
  // A 204 carries no body; a delete has nothing to say beyond succeeding.
  if (res.status === 204) {
    return undefined as T;
  }
  return res.json() as Promise<T>;
}

// basePath is the one place the two kinds' routes differ.
export function basePath(kind: TableSourceKind, id: string): string {
  return kind === "asset" ? `/api/v1/portal/assets/${id}/tables` : `/api/v1/resources/${id}/tables`;
}

export const tablesKey = (kind: TableSourceKind, id: string) => ["tables", kind, id];

// useTableRegistrations lists the tables registered over one file. It is
// disabled without an id so a panel can mount before its record loads.
//
// While a conversion to Parquet runs (#3147) it reads again every few seconds,
// so the progress moves and the table appears when it is made, and stops once
// none is running.
export function useTableRegistrations(kind: TableSourceKind, id: string | undefined) {
  return useQuery({
    queryKey: tablesKey(kind, id ?? ""),
    queryFn: () => tableFetch<TableRegistrationList>(basePath(kind, id as string)),
    enabled: Boolean(id),
    refetchInterval: (query) => (converting(query.state.data) ? CONVERSION_POLL_MS : false),
  });
}

// CONVERSION_POLL_MS is how often a panel reads a running conversion again.
export const CONVERSION_POLL_MS = 3000;

function converting(list: TableRegistrationList | undefined): boolean {
  return anyConverting(list?.table_registrations);
}

function anyConverting(rows: TableRegistration[] | undefined): boolean {
  return (rows ?? []).some((r) => r.state === "converting");
}

// useTableConnections lists the connections this person can register onto.
// It is the picker's only source, so a connection it offers is one the
// registrar accepts; an empty list means no connection here can hold a table.
export function useTableConnections(enabled = true) {
  return useQuery({
    queryKey: ["table-connections"],
    queryFn: () => tableFetch<TableConnectionList>("/api/v1/table-connections"),
    enabled,
    // Connections change when an administrator edits configuration, not while
    // somebody is filling in a form.
    staleTime: 5 * 60 * 1000,
  });
}

// invalidateCorrectedSource refreshes what a correction changed about the file
// itself: its version trail and the record carrying its size, type, and head.
// The queries differ per kind because the trails do -- a managed resource
// records a revision, a portal asset records a version.
export function invalidateCorrectedSource(
  qc: ReturnType<typeof useQueryClient>,
  kind: TableSourceKind,
  id: string,
): void {
  if (kind === "resource") {
    // One prefix: the detail read and the version trail are both under it.
    void qc.invalidateQueries({ queryKey: ["resources"] });
    return;
  }
  void qc.invalidateQueries({ queryKey: ["asset", id] });
  void qc.invalidateQueries({ queryKey: ["asset-content", id] });
  void qc.invalidateQueries({ queryKey: ["asset-versions", id] });
  void qc.invalidateQueries({ queryKey: ["assets"] });
}

// invalidateScratchTables refreshes the cross-source listing after a
// registration is added or dropped. It is called from the per-source
// mutations because those are the only two doors: the listing has no register
// action of its own, and its unregister goes through the source's own route.
export function invalidateScratchTables(qc: ReturnType<typeof useQueryClient>): void {
  void qc.invalidateQueries({ queryKey: ["scratch-tables"] });
  void qc.invalidateQueries({ queryKey: ["scratch-table"] });
}
