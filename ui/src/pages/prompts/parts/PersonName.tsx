import { useName } from "@/api/portal/hooks/names";
import { useAuthStore } from "@/stores/auth";

/** A person inside a sentence: "you", or their name. */
export function PersonName({ email, start = false }: { email: string; /** It begins the sentence. */ start?: boolean }) {
  const name = useName(email);
  const me = useAuthStore((s) => s.user?.email);
  if (email && email.toLowerCase() === me?.toLowerCase()) return start ? "You" : "you";
  return <bdi>{name ?? (email || (start ? "Somebody" : "somebody"))}</bdi>;
}
