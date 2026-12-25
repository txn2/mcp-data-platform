import { useAuthStore } from "@/stores/auth";

/** Whether an address is the reader's own. */
export function useIsMe(email: string | undefined): boolean {
  const me = useAuthStore((s) => s.user?.email);
  return Boolean(me && email) && me!.toLowerCase() === email!.toLowerCase();
}
