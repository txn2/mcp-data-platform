import { useDirectoryUsers } from "@/api/portal/hooks";
import type { DirectoryUser } from "@/api/portal/types";

/** fullName is a directory entry's name, or "". */
const fullName = (u: DirectoryUser | undefined): string => (u ? [u.first_name, u.last_name].filter(Boolean).join(" ") : "");

/**
 * usePerson is what the directory holds for an address: their name, whether
 * they have signed in yet, and whether they have an account at all. Until the
 * directory answers, and when it cannot, nobody is a guest.
 */
export function usePerson(email: string): { name: string; guest: boolean; invited: boolean; known: boolean } {
  const { data, isSuccess } = useDirectoryUsers(email, email !== "", { limit: 5 });
  const match = data?.users.find((u) => u.email.toLowerCase() === email.toLowerCase());
  return { name: fullName(match), guest: isSuccess && email !== "" && !match, invited: match?.confirmed === false, known: match !== undefined };
}
