import { useQuery } from "@tanstack/react-query";
import { useAuthStore } from "@/stores/auth";
import { apiFetch } from "../client";

// DEFAULT_MAX_BYTES is what an upload dialog assumes when the server reports no
// limit. It matches resource.MaxUploadBytes, the write routes' own default
// (#1628).
const DEFAULT_MAX_BYTES = 1024 * 1024 * 1024;

/**
 * The largest file the deployment accepts now. An administrator may have
 * changed it since the page was opened (#3572), so a dialog asks again each
 * time it opens; until the answer arrives, and where it does not, the limit
 * the session started with applies.
 */
export function useUploadLimit(enabled = true): number {
  const started = useAuthStore((s) => s.user?.max_upload_bytes);
  const { data } = useQuery({
    queryKey: ["portal", "upload-limit"],
    queryFn: async () => (await apiFetch<{ max_upload_bytes?: number }>("/me")).max_upload_bytes ?? 0,
    enabled,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });
  return data || started || DEFAULT_MAX_BYTES;
}

/** Why a file over the limit is refused, and who can change that. */
export const UPLOAD_LIMIT_OWNER = "which an administrator can change in Admin > Settings > Resources";
