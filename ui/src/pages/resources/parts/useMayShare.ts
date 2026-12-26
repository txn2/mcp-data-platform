import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useAuthStore } from "@/stores/auth";

/** Whether the reader can share files that are theirs. Somebody from outside shares what they uploaded back. */
export function useMayShare(): boolean {
  const { external } = usePortalAccess();
  return useAuthStore((s) => s.canShare()) || external;
}
