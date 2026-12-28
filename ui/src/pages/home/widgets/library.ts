import type { LibraryItem } from "@/api/portal/hooks/library";
import { useNames } from "@/api/portal/hooks/names";
import { useAuthStore } from "@/stores/auth";
import type { Who } from "../words";

/** The names of the people behind what is listed, and "you" for the reader. */
export function useWho(items: LibraryItem[]): Who {
  const me = useAuthStore((s) => s.user?.email?.toLowerCase());
  const names = useNames(items.map(({ kind, owner_email, lead_email, changed_by }) => ({ project: lead_email, page: changed_by })[kind as string] ?? owner_email));
  return (email) => {
    const key = email?.toLowerCase();
    if (!key) return "";
    return key === me ? "you" : (names[key] ?? email!);
  };
}
