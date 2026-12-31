import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { saveSetting, useReread } from "./settingSections";

// Jobs that only an automation of the company can do for the platform, such as
// telling its network about each new web address (#2659, #3522).

export interface IntegrationBinding {
  operation: string;
  script_id: string;
  interval_seconds: number;
  current_run_id?: string;
  retry_requested?: boolean;
  last_run_id?: string;
  /** Left out before the first run has ended. */
  last_status?: "succeeded" | "failed" | "canceled";
  last_reason?: "change" | "timer";
  /** What the automation raised, or why it could not run. */
  last_error?: string;
  last_finished_at?: string;
}

export interface IntegrationItem {
  key: string;
  entry: Record<string, unknown>;
  status: "pending" | "ready" | "failed";
  message?: string;
  /** When the automation first said that the address is not ready yet. */
  pending_since?: string;
  /** That was over an hour ago. */
  overdue?: boolean;
}

export interface Integration {
  operation: string;
  label: string;
  binding?: IntegrationBinding;
  script_name?: string;
  /** The approved version that runs. 0 or missing where none is approved. */
  running_version?: number;
  approved_by?: string;
  items: IntegrationItem[];
}

/** An automation that can do the job. */
export interface Candidate {
  id: string;
  name: string;
  owner_email: string;
  version: number;
  /** The approved version, 0 for none. */
  running_version: number;
  /** Whether that version does this job too. */
  running_serves: boolean;
}

export interface Candidates {
  scripts: Candidate[];
  /** Those that cannot, with why in a sentence. */
  not_fitting?: { id: string; name: string; owner_email: string; version: number; kind: "not_written" | "code_error"; reason: string }[];
}

const at = (operation: string) => `/integrations/${encodeURIComponent(operation)}`;

/** The automations that can do the job, and those that cannot with the reason. */
export const useCandidates = (operation: string, search: string) =>
  useQuery({ queryKey: ["integrations", operation, "automations", search], queryFn: () => apiFetch<Candidates>(`${at(operation)}/scripts?${new URLSearchParams(search ? { search } : {})}`), placeholderData: keepPreviousData });

export interface IntegrationChoice {
  script_id: string;
  interval_seconds: number;
  /** Approves `version`, to run with the access of whoever saves. */
  approve?: boolean;
  /** The version whose code was read. */
  version?: number;
}

export { newerVersion, type NewerVersion } from "@/api/changes";

export function useChooseIntegration(operation: string) {
  const reread = useReread("integrations");
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ choice, version }: { choice: IntegrationChoice; version?: string }) => saveSetting<IntegrationBinding>(at(operation), choice, version),
    onSettled: () => {
      void reread();
      void qc.invalidateQueries({ queryKey: ["integrations", operation] });
    },
  });
}

export function useStopIntegration(operation: string) {
  const reread = useReread("integrations");
  return useMutation({ mutationFn: (version: string | undefined) => saveSetting(at(operation), undefined, version, "DELETE"), onSettled: () => void reread() });
}

export function useRunIntegration(operation: string) {
  const reread = useReread("integrations");
  return useMutation({ mutationFn: () => apiFetch(`${at(operation)}/retry`, { method: "POST" }), onSettled: () => void reread() });
}
