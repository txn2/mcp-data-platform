import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";

// How an application database is doing (#3467): the numbers, what needs
// attention, the sessions, the queries and the tables.

export const databasePath = (name: string) => `/connection-instances/appdb/${encodeURIComponent(name)}`;
/** Everything that was read from one application database. A change makes its own part of it out of date. */
export const databaseKey = (name: string, ...part: unknown[]) => ["appdb", name, ...part];

export type FindingKind =
  | "transaction_id_age" | "idle_in_transaction" | "connections" | "invalid_index" | "dead_tuples"
  | "unused_index" | "duplicate_index" | "blocking" | "long_running" | "drift";

export interface Finding {
  kind: FindingKind;
  level: "critical" | "warning" | "info";
  value: number;
  threshold?: number;
  table?: string;
  index?: string;
  indexes?: string[] | null;
  pid?: number;
  blocked_by?: number[] | null;
  size_bytes?: number;
}

export interface Session {
  pid: number;
  user: string;
  application: string;
  state: string;
  seconds: number;
  state_seconds: number;
  query: string;
  may_stop: boolean;
}

export interface Waiting {
  pid: number;
  user: string;
  application: string;
  query: string;
  seconds: number;
  blocked_by: number[] | null;
  may_stop: boolean;
  holders: Session[] | null;
}

export interface Query {
  query_id: string;
  query: string;
  calls: number;
  total_ms: number;
  mean_ms: number;
  max_ms: number;
  rows: number;
}

export interface Health {
  generated_at: string;
  status?: "healthy" | "warning" | "critical";
  findings: Finding[] | null;
  server: {
    version: string;
    database: string;
    size_bytes: number;
    tables: number;
    transaction_id_age: number;
    cache_hit_ratio: number;
    in_recovery: boolean;
    stats_reset?: string;
  };
  connections: { max: number; total: number };
  sessions: Session[] | null;
  blocking: Waiting[] | null;
  statements: { installed: boolean; since?: string; top: Query[] | null; hidden_other_roles: number };
  extensions: { name: string; version: string }[] | null;
  /** How the structure stands against the migrations, as last compared. */
  drift?: { checked_at?: string; differences: number; schemas: string[] | null; unchecked: string[] | null } | null;
  /** The parts that could not be read, by name. The others are right. */
  errors: { section: string; error: string }[] | null;
}

export function useHealth(name: string, enabled = true) {
  return useQuery({ queryKey: databaseKey(name, "health"), queryFn: () => apiFetch<Health>(`${databasePath(name)}/health`), enabled });
}

/** Reads the numbers again. What was read before stays when the database does not answer. */
export function useCheckNow(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<Health>(`${databasePath(name)}/health`),
    onSuccess: (health) => {
      qc.setQueryData(databaseKey(name, "health"), health);
      void qc.invalidateQueries({ queryKey: databaseKey(name, "days") });
      void qc.invalidateQueries({ queryKey: databaseKey(name, "tables") });
    },
  });
}

/** The numbers of one day. A day without any is not in the answer. */
export interface HealthDay {
  date: string;
  size_bytes: number;
  idle_in_transaction: number;
  dead_percent: number;
  dead_table?: string;
  connections: number;
}

export function useHealthDays(name: string, days = 7) {
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return useQuery({
    queryKey: databaseKey(name, "days", days, tz),
    queryFn: () => apiFetch<{ days: HealthDay[] | null }>(`${databasePath(name)}/health/days?${new URLSearchParams({ days: String(days), tz })}`).then((a) => a.days ?? []),
  });
}

export interface TableStats {
  schema: string;
  name: string;
  size_bytes: number;
  row_estimate: number;
  dead_tuples: number;
  dead_ratio: number;
  last_vacuum?: string;
  last_autovacuum?: string;
  last_analyze?: string;
  last_autoanalyze?: string;
}

export const useTables = (name: string, state: ListState, perPage: number) =>
  useServerList<TableStats, { capped?: boolean }>({ queryKey: databaseKey(name, "tables"), path: `${databasePath(name)}/tables/list`, state, admin: true, perPage });

export type Signal = "cancel" | "terminate";

/** Stops a query, or ends the session with it. It may have ended by itself before. */
export function useSignal(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ pid, signal }: { pid: number; signal: Signal }) => apiFetch<{ sent: boolean }>(`${databasePath(name)}/backends/${pid}/${signal}`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: databaseKey(name, "health") });
      void qc.invalidateQueries({ queryKey: databaseKey(name, "upkeep") });
    },
  });
}
