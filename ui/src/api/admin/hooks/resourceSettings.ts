import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The Resources section of Admin > Settings (#3153, #3572): how large an
// upload, a zip of a folder and an extracted archive may be.

/** The limits as saved; 0 is one not set here. */
export interface ResourceSettings {
  /** The largest zip, in bytes. */
  zip_max_bytes: number;
  /** The largest upload, in bytes. */
  max_upload_bytes: number;
  /** How many files an archive may hold. */
  extract_max_members: number;
  /** The largest extracted file, in bytes. */
  extract_max_member_bytes: number;
  /** What the extracted files may add up to, in bytes. */
  extract_max_total_bytes: number;
}

export type ResourceLimitName = keyof ResourceSettings;

/** One limit in force: its value, where it comes from, and what applies once the saved value is cleared. */
export interface ResourceLimit {
  value: number;
  source: "settings" | "config" | "default";
  unset_value: number;
  unset_source: "config" | "default";
  min: number;
  max: number;
  /** The configuration file's key; absent where it has none. */
  config_key?: string;
}

export interface ResourceSettingsResponse extends ResourceSettings {
  limits: Record<ResourceLimitName, ResourceLimit>;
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

/** Saves the limits named; one left out keeps what is saved, and 0 clears it. */
export function useSetResourceSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (settings: Partial<ResourceSettings>) =>
      apiFetch<ResourceSettingsResponse>("/settings/resources", { method: "PUT", body: JSON.stringify(settings) }),
    onSuccess: (data) => qc.setQueryData(SETTINGS, data),
  });
}
