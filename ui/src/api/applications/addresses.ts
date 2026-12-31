import { useQuery } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";

/**
 * The Site routing script's status for one hostname (#2659), present only while
 * an administrator has chosen a routing script. Pending until the script
 * answers, and while it says that the hostname is not ready yet, since
 * pending_since; overdue once that is over an hour ago. A message the script returned is shown as text. When the script
 * itself failed, message is one sentence and script_failed is set; run_id and
 * run_error reach administrators only.
 */
export interface Routing {
  status: "pending" | "ready" | "failed";
  message: string;
  checked_at?: string;
  pending_since?: string;
  overdue?: boolean;
  script_failed?: boolean;
  run_id?: string;
  /** The script the failing run belongs to, which its page is under. */
  run_script_id?: string;
  run_error?: string;
}

/** Where an application answers: its page origin, its domains and the origin's routing status. */
export interface ApplicationAddresses {
  page_origin: string;
  domains: string[];
  page_origin_routing?: Routing;
}

export function useApplicationAddresses(application: string) {
  return useQuery({
    queryKey: ["application-addresses", application],
    queryFn: () => apiFetch<ApplicationAddresses>(`/application-addresses/${encodeURIComponent(application)}`),
    retry: false,
  });
}
