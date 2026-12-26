import { useAuthStore } from "@/stores/auth";

/**
 * Whether the reader decides about insights, writes pages and undoes changes:
 * the ones whose persona has the tool for it, and administrators, as the
 * server decides it.
 */
export const useReviews = (): boolean => useAuthStore((s) => (s.user?.tools?.includes("apply_knowledge") ?? false) || s.isAdmin());
