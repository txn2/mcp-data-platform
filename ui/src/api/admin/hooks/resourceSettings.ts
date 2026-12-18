import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The Resources section of Admin > Settings (#3153): how large a zip of a
// folder may be.

export interface ResourceSettings {
  /** The largest zip, in bytes; 0 is the default. */
  zip_max_bytes: number;
}

export interface ResourceSettingsResponse extends ResourceSettings {
  default_zip_max_bytes: number;
  updated_by?: string;
  updated_at?: string;
}

const SETTINGS = ["settings", "resources"] as const;

export function useResourceSettings() {
  return useQuery({
    queryKey: SETTINGS,
    queryFn: () => apiFetch<ResourceSettingsResponse>("/settings/resources"),
  });
}

export function useSetResourceSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (settings: ResourceSettings) =>
      apiFetch<ResourceSettingsResponse>("/settings/resources", { method: "PUT", body: JSON.stringify(settings) }),
    onSuccess: (data) => qc.setQueryData(SETTINGS, data),
  });
}
