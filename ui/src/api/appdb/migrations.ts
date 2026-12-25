import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { toastWithUndo } from "@/api/changes";
import { APPLICATIONS } from "@/api/applications/list";
import type { AppRow } from "@/api/applications/list";
import type { ServerList } from "@/api/list";
import { apiFetch as portalFetch } from "@/api/portal/client";
import { databaseKey, databasePath } from "./health";

// The structure of an application database (#3468): its schemas, their
// migrations, what differs from them, and taking a schema over.

export interface SchemaRow {
  name: string;
  /** Whether it is in the database now. One that is not has migrations that wait. */
  exists: boolean;
  tables: number;
  migrations: number;
  application?: { id: string; name: string; environments: string[] | null } | null;
}

export const useSchemas = (name: string) =>
  useQuery({ queryKey: databaseKey(name, "schemas"), queryFn: () => apiFetch<{ items: SchemaRow[] | null }>(`${databasePath(name)}/schemas`).then((a) => a.items ?? []) });

export interface Migration {
  version: number;
  name: string;
  /** drift: applied, but not as the portal has it. */
  state: "pending" | "applied" | "drift";
  up: string;
  down?: string;
  transactional: boolean;
  applied_at?: string;
  applied_by?: string;
  author?: string;
  created_at: string;
}

export interface MigrationEvent {
  event: string;
  version?: number;
  actor?: string;
  at: string;
  duration_ms?: number;
  detail?: string;
}

/** A migration that the portal and the record in the database do not agree on. */
export interface RecordProblem {
  version: number;
  kind: "unknown" | "changed" | "skipped";
  reason: string;
}

export interface MigrationReport {
  current_version: number;
  migrations: Migration[] | null;
  drift: RecordProblem[] | null;
  events: MigrationEvent[] | null;
}

const of = (path: string, schema: string) => `${path}?${new URLSearchParams({ schema })}`;

export const useMigrations = (name: string, schema: string | undefined) =>
  useQuery({
    queryKey: databaseKey(name, "migrations", schema),
    queryFn: () => apiFetch<MigrationReport>(of(`${databasePath(name)}/migrations`, schema!)),
    enabled: schema !== undefined,
  });

export interface TriedObject {
  kind: string;
  schema?: string;
  table?: string;
  name: string;
  change: "new" | "changed" | "removed";
  definition?: string;
}

export interface Lock {
  mode: string;
  relation: string;
}

/** What the waiting migrations did when they were tried. Nothing of it is kept. */
export interface Tried {
  migrations: number[] | null;
  /** They run outside a transaction, so a try could not be taken back. */
  unplanned: number[] | null;
  locks: Lock[] | null;
  objects: TriedObject[] | null;
}

/** Runs the waiting migrations and takes them back. The history says so. */
export function useTry(name: string, schema: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<Tried>(of(`${databasePath(name)}/migrations/plan`, schema), { method: "POST" }),
    onSettled: () => void qc.invalidateQueries({ queryKey: databaseKey(name, "migrations", schema) }),
  });
}

export interface Difference {
  kind: string;
  object: string;
  change: "added" | "missing" | "changed";
  live?: string;
  expected?: string;
}

export type WhyNot = "no_migrations" | "not_applied" | "record_differs" | "may_not_create_databases" | "no_answer" | "failed";

export interface Compared {
  schema: string;
  checked: boolean;
  checked_at: string;
  why?: WhyNot | "";
  reason?: string;
  differences: Difference[] | null;
}

/** Builds the schema from its migrations in a test database and compares. It takes some seconds. */
export const useCompared = (name: string, schema: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: databaseKey(name, "drift", schema),
    queryFn: () => apiFetch<{ schemas: Compared[] | null }>(of(`${databasePath(name)}/drift`, schema!)).then((a) => a.schemas?.find((s) => s.schema === schema) ?? null),
    enabled: enabled && schema !== undefined,
    staleTime: Infinity,
  });

export interface TakenOver {
  adopted: boolean;
  version: number;
  unsupported: { kind: string; name: string }[] | null;
  differences: Difference[] | null;
}

/** Writes the structure of a schema down as migration 1. There is no way back. */
export function useTakeOver(name: string, schema: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<TakenOver>(of(`${databasePath(name)}/adopt`, schema), { method: "POST" }),
    onSuccess: ({ adopted }) => {
      if (adopted) for (const part of ["schemas", "migrations", "drift"]) void qc.invalidateQueries({ queryKey: databaseKey(name, part) });
    },
  });
}

/** The ones that have no schema yet. */
export const useWithoutSchema = () =>
  useQuery({
    queryKey: [...APPLICATIONS, "names", "without-schema"],
    queryFn: () => portalFetch<ServerList<AppRow>>(`/application-list?${new URLSearchParams([["sort", "name"], ["per_page", "200"], ["f.schema", "no"]])}`),
  });

/** Gives the schema to an application, with Undo. */
export function useGiveSchema(name: string, schema: string) {
  const qc = useQueryClient();
  const id = `${name}/${schema}`;
  const parts = (app: string) => `/applications/${encodeURIComponent(app)}/parts`;
  const again = () => {
    void qc.invalidateQueries({ queryKey: databaseKey(name, "schemas") });
    void qc.invalidateQueries({ queryKey: databaseKey(name, "migrations", schema) });
    void qc.invalidateQueries({ queryKey: APPLICATIONS });
  };
  return useMutation({
    mutationFn: ({ app }: { app: string; called: string }) => portalFetch<unknown>(parts(app), { method: "POST", body: JSON.stringify({ kind: "schema", id }) }),
    onSuccess: (_answer, { app, called }) => {
      again();
      toastWithUndo(`The schema belongs to the application “${called}” now`, () => portalFetch<unknown>(`${parts(app)}/schema/${encodeURIComponent(id)}`, { method: "DELETE" }), again);
    },
  });
}
