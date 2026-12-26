import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "@/api/portal/client";
import { post, siteKey, sitePath } from "./base";

// The check of the scripts of a release (#3391, #3392). It runs after a
// release is made, where a site asks for it, and never holds the release up.

export type CheckStatus = "queued" | "running" | "clean" | "errors" | "over_limit" | "unsupported" | "failed";

export interface ScriptMistake {
  /** Empty where it is about the whole site. */
  file?: string;
  line?: number;
  message: string;
}
export interface ScriptCheck {
  id: number;
  status: CheckStatus;
  /** How many others are checked first. */
  ahead?: number;
  result?: {
    diagnostics: ScriptMistake[];
    /** Packages that could not be read, so mistakes in their use are not found. */
    missing: string[];
    unverifiable: string[];
    message?: string;
  };
}

const key = (site: string) => [...siteKey(site), "scripts"];
export const isChecking = (status: CheckStatus | undefined) => status === "queued" || status === "running";

/** The newest check of each release, by its number. */
export const useScriptChecks = (site: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key(site), "all"],
    enabled,
    queryFn: () => apiFetch<{ releases?: Record<string, { status: CheckStatus; errors: number }> }>(sitePath(site, "/typechecks")),
    refetchInterval: (q) => (Object.values(q.state.data?.releases ?? {}).some((c) => isChecking(c.status)) ? 3_000 : false),
  });

export const useScriptCheck = (site: string, release: number, enabled: boolean) =>
  useQuery({
    queryKey: [...key(site), release],
    enabled,
    queryFn: () => apiFetch<{ check?: ScriptCheck | null }>(sitePath(site, `/releases/${release}/typecheck`)),
    refetchInterval: (q) => (isChecking(q.state.data?.check?.status) ? 2_000 : false),
  });

export function useCheckAgain(site: string, release: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => post<{ check?: ScriptCheck }>(sitePath(site, `/releases/${release}/typecheck`)),
    onSuccess: (view) => {
      qc.setQueryData([...key(site), release], view);
      void qc.invalidateQueries({ queryKey: key(site) });
    },
  });
}
