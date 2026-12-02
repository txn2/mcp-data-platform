import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { scriptsKey } from "./scriptKeys";

// ScriptRenameLoader is one version that can still run and loads a library a
// rename is refused for (#2875).
export interface ScriptRenameLoader {
  script_id: string;
  script: string;
  owner: string;
  version: number;
  /** latest, release, approved or run: why the version can run. */
  why: "latest" | "release" | "approved" | "run";
  application?: string;
}

// ScriptRenamePreview is what renaming a script changes, said before it is
// made: what stays, what changes, and what stays as it was that a reader may
// expect to change, one sentence each, written by the platform.
export interface ScriptRenamePreview {
  script: string;
  to: string;
  problem?: string;
  loaders: ScriptRenameLoader[];
  outputs: number;
  stays: string[];
  changes: string[];
  unchanged: string[];
  waits_on_person: boolean;
}

/** The preview of renaming a script to to, read once to is a name worth asking about. */
export function useScriptRenamePreview(scriptID: string, to: string) {
  return useQuery({
    queryKey: [...scriptsKey, scriptID, "rename", to] as const,
    queryFn: () => apiFetch<ScriptRenamePreview>(`/scripts/${scriptID}/rename?to=${encodeURIComponent(to)}`),
    enabled: to !== "",
  });
}

/** Renames a script (#2875); every script query is read again. */
export function useRenameScript(scriptID: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      apiFetch<{ id: string; name: string; renamed_from: string }>(`/scripts/${scriptID}/name`, {
        method: "PUT",
        body: JSON.stringify({ name }),
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: scriptsKey }),
  });
}

/** The rule a script's name follows, as the server checks it. */
export const SCRIPT_NAME_RE = /^[a-z0-9][a-z0-9_-]{0,127}$/;
