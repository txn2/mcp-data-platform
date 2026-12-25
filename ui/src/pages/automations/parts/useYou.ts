import { useNames } from "@/api/portal/hooks/names";
import { useAuthStore } from "@/stores/auth";

/** Names of people, with "You" for the reader. */
export function useYou(nameOf: (email: string) => string) {
  const me = useAuthStore((s) => s.user?.email)?.toLowerCase();
  return (email: string) => (me && email.toLowerCase() === me ? "You" : nameOf(email));
}

/** The names of a few people on the page of one thing. */
export function usePeople(emails: (string | undefined)[]) {
  const names = useNames(emails);
  return useYou((email) => names[email.toLowerCase()] ?? email);
}
