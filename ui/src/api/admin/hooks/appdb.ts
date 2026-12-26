import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { Recipients } from "./settingSections";

// The alerts of every application database, and what tests left on one. How a
// database is doing, its migrations, the console and upkeep are in api/appdb.

const base = (name: string) => `/connection-instances/appdb/${encodeURIComponent(name)}`;

export interface AppDBThresholds {
  warning: number;
  critical: number;
}

export interface AppDBHealthSettings {
  /** Who the alerts tell (#2909). */
  recipients: Recipients;
  interval_seconds: number;
  history_days: number;
  long_running_seconds: number;
  transaction_id_age: AppDBThresholds;
  idle_in_transaction_seconds: AppDBThresholds;
  connections_percent: AppDBThresholds;
  invalid_indexes: AppDBThresholds;
  dead_tuple_percent: AppDBThresholds;
  drift_objects: AppDBThresholds;
  updated_by?: string;
  updated_at?: string;
}

export function useAppDBHealthSettings() {
  return useQuery({
    queryKey: ["appdb-health-settings"],
    queryFn: () => apiFetch<AppDBHealthSettings>("/appdb-health/settings"),
  });
}

// ---------------------------------------------------------------------------
// The databases script tests left on a server (#2937).
// ---------------------------------------------------------------------------

export interface TestLeftovers {
  /** The connection whose server it is: this one, or its test connection. */
  connection: string;
  databases: { name: string; created_at: string; size_bytes: number; half_removed: boolean }[];
  limit: number;
  /** No test database is made until some are removed. */
  stopped: boolean;
  tried_at?: string;
  error?: string;
  every_seconds: number;
}

const testDatabasesKey = (name: string) => ["appdb", name, "test-databases"];

export function useTestDatabases(name: string) {
  return useQuery({ queryKey: testDatabasesKey(name), queryFn: () => apiFetch<TestLeftovers>(`${base(name)}/test-databases`) });
}

export function useRemoveTestDatabases(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<TestLeftovers>(`${base(name)}/test-databases/remove`, { method: "POST" }),
    onSuccess: (left) => qc.setQueryData(testDatabasesKey(name), left),
  });
}
