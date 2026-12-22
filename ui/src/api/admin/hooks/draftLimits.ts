import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The Draft limits section of Admin > Settings (#3246): how long people other
// than administrators may run a draft, by persona. Written by hand beside the
// generated types until the lead regenerates them.

export interface PersonaDraftLimit {
  persona: string;
  seconds: number;
}

export interface DraftLimits {
  personas: PersonaDraftLimit[];
}

export interface DraftLimitsResponse extends DraftLimits {
  /** scripts.draft.max_seconds: an administrator's limit and every persona's ceiling. */
  max_seconds: number;
  /** Everyone else's limit. */
  default_seconds: number;
  updated_by?: string;
  updated_at?: string;
}

const LIMITS = ["settings", "draft-limits"] as const;

export function useDraftLimits() {
  return useQuery({
    queryKey: LIMITS,
    queryFn: () => apiFetch<DraftLimitsResponse>("/settings/draft-limits"),
  });
}

export function useSetDraftLimits() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (limits: DraftLimits) =>
      apiFetch<DraftLimitsResponse>("/settings/draft-limits", {
        method: "PUT",
        body: JSON.stringify(limits),
      }),
    onSuccess: (data) => qc.setQueryData(LIMITS, data),
  });
}
