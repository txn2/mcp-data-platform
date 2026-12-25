import { useName } from "@/api/portal/hooks/names";

/** A person's name inside a sentence, or the address where there is no name. */
export function Named({ email }: { email: string }) {
  return <bdi>{useName(email) ?? email}</bdi>;
}
