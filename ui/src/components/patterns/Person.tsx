import { Who, type WhoProps } from "@/components/ui/values";
import { useName } from "@/api/portal/hooks/names";
import { useAuthStore } from "@/stores/auth";

/** A person known by their address, shown by name: "You" for the reader. */
export function Person({ email, you, ...rest }: Omit<WhoProps, "email"> & { /** Left out by the server where it is not known. */ email?: string }) {
  const name = useName(rest.name ? undefined : email);
  const me = useAuthStore((s) => s.user?.email);
  return <Who {...rest} email={email} name={rest.name ?? name} you={you ?? (Boolean(me) && me!.toLowerCase() === email?.toLowerCase())} />;
}

/** A name inside a sentence. */
export function PersonName({ email, you = "You" }: { email?: string; you?: "You" | "you" }) {
  const name = useName(email);
  const me = useAuthStore((st) => st.user?.email);
  return <bdi>{email ? (me?.toLowerCase() === email.toLowerCase() ? you : name || email) : "Unknown"}</bdi>;
}
