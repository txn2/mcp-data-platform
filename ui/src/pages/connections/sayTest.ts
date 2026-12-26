import type { TestAnswer } from "@/api/admin/hooks/connectionList";
import { sayReason } from "./words";

const SHORT = 120;

/** How a test ended, in one sentence. */
export function sayTest(name: string, { ok, refused, error, detail }: TestAnswer): string {
  if (ok) return `“${name}” is working`;
  if (error?.startsWith("Not tested")) return `“${name}” was not tested: a secret that it uses has no value yet`;
  if (refused) return `“${name}” responded but rejected the key or password`;
  const why = sayReason(error || detail);
  return `“${name}” did not respond${why ? `: ${why.length > SHORT ? `${why.slice(0, SHORT)}…` : why}` : ""}`;
}
