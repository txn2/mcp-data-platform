import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/admin/client";
import { databaseKey, databasePath } from "./health";

// Cleaning up an application database (#3469). It goes on when the page is
// left, and the server says how it ended.

export type UpkeepCommand = "analyze" | "vacuum" | "vacuum_full" | "reindex";

export interface UpkeepDone {
  id: string;
  at: string;
  by?: string;
  command: UpkeepCommand;
  table?: string;
  done: boolean;
  duration_ms: number;
  reason?: "table_in_use" | "too_long" | "stopped" | "failed" | "";
  /** What the record keeps of the database's error, without values of rows. */
  said?: string;
}

export interface UpkeepRunning {
  pid: number;
  user: string;
  statement: string;
  seconds: number;
  may_stop: boolean;
}

export interface Upkeep {
  running: UpkeepRunning[] | null;
  /** false: the database did not say what runs. */
  running_known: boolean;
  items: UpkeepDone[] | null;
}

const LOOKS_AGAIN = 3_000;

/** `started` is what was started here. It can take a moment until it is seen running. */
export const useUpkeep = (name: string, started?: string) =>
  useQuery({
    queryKey: databaseKey(name, "upkeep"),
    queryFn: () => apiFetch<Upkeep>(`${databasePath(name)}/maintenance`),
    refetchInterval: (q) => (q.state.data?.running?.length || (started && !q.state.data?.items?.some((i) => i.id === started)) ? LOOKS_AGAIN : false),
  });

export interface UpkeepStarted {
  id: string;
  statement: string;
  started_at: string;
  stops_after_seconds: number;
}

/** Starts it and does not wait for its end. */
export function useStartUpkeep(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ command, table }: { command: UpkeepCommand; table?: string }) =>
      apiFetch<UpkeepStarted>(`${databasePath(name)}/maintenance`, { method: "POST", body: JSON.stringify({ command, table, background: true }) }),
    onSettled: () => void qc.invalidateQueries({ queryKey: databaseKey(name, "upkeep") }),
  });
}
